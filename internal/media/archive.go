// Package media moves image files without modifying learning records.
package media

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
	"sync"
)

const (
	MaxZIPBytes   = 64 << 20
	maxTotalBytes = 60 << 20
	maxImageBytes = 10 << 20
	maxZIPEntries = 2000
	maxPathLength = 240
)

var (
	ErrInvalid  = errors.New("tệp ảnh hoặc cấu trúc ZIP không hợp lệ")
	ErrTooLarge = errors.New("bản sao ảnh vượt giới hạn dung lượng hoặc số tệp")
	ErrConflict = errors.New("đường dẫn ảnh đã có nội dung khác")
	ErrEmpty    = errors.New("chưa có ảnh để xuất")
)

type Store struct {
	directory string
	mu        sync.RWMutex
}

func NewStore(directory string) *Store {
	return &Store{directory: directory}
}

func (s *Store) Export(ctx context.Context, dst io.Writer) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	root, err := os.OpenRoot(s.directory)
	if errors.Is(err, fs.ErrNotExist) {
		return ErrEmpty
	}
	if err != nil {
		return err
	}
	defer root.Close()

	archive := zip.NewWriter(dst)
	var count, size int
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if !validPath(name) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || imageType(name) == "" {
			return nil
		}
		if count == maxZIPEntries {
			return ErrTooLarge
		}
		image, err := openImage(root, name)
		if err != nil {
			return err
		}
		size += len(image)
		if size > maxTotalBytes {
			return ErrTooLarge
		}
		writer, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return err
		}
		if _, err := writer.Write(image); err != nil {
			return err
		}
		count++
		return nil
	})
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrEmpty
	}
	return archive.Close()
}

func validPath(name string) bool {
	if name == "." || len(name) > maxPathLength || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") {
		return false
	}
	for component := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(component, ".") || strings.ContainsAny(component, "\x00\r\n\t") {
			return false
		}
	}
	return true
}

func imageType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	default:
		return ""
	}
}

func openImage(root *os.Root, name string) ([]byte, error) {
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readImage(file, name)
}

func readImage(file io.Reader, name string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(file, maxImageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxImageBytes {
		return nil, fmt.Errorf("%w: ảnh %s lớn hơn 10 MiB", ErrTooLarge, name)
	}
	if kind := imageType(name); kind == "" || http.DetectContentType(data) != kind {
		return nil, fmt.Errorf("%w: %s", ErrInvalid, name)
	}
	return data, nil
}
