package media

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
)

type ImportResult struct {
	Added   int `json:"added"`
	Skipped int `json:"skipped"`
}

type stagedImage struct {
	file string
	name string
}

func (s *Store) Import(ctx context.Context, src io.ReaderAt, size int64) (ImportResult, error) {
	if size > MaxZIPBytes {
		return ImportResult{}, ErrTooLarge
	}
	archive, err := zip.NewReader(src, size)
	if err != nil {
		return ImportResult{}, ErrInvalid
	}
	if len(archive.File) > maxZIPEntries {
		return ImportResult{}, ErrTooLarge
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.directory, 0o755); err != nil {
		return ImportResult{}, err
	}
	root, err := os.OpenRoot(s.directory)
	if err != nil {
		return ImportResult{}, err
	}
	defer root.Close()

	stage := ".import-" + rand.Text()
	if err := root.Mkdir(stage, 0o700); err != nil {
		return ImportResult{}, err
	}
	defer root.RemoveAll(stage)

	pending, skipped, err := stageImages(ctx, root, stage, archive.File)
	if err != nil {
		return ImportResult{}, err
	}
	if err := publishImages(ctx, root, pending); err != nil {
		return ImportResult{}, err
	}
	return ImportResult{Added: len(pending), Skipped: skipped}, nil
}

func stageImages(ctx context.Context, root *os.Root, stage string, entries []*zip.File) ([]stagedImage, int, error) {
	var pending []stagedImage
	skipped, size := 0, 0
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		if entry.FileInfo().IsDir() {
			if !validPath(strings.TrimSuffix(entry.Name, "/")) {
				return nil, 0, ErrInvalid
			}
			continue
		}
		name := entry.Name
		if !validPath(name) || !entry.Mode().IsRegular() || imageType(name) == "" || seen[name] {
			return nil, 0, ErrInvalid
		}
		seen[name] = true
		if entry.UncompressedSize64 > maxImageBytes || entry.UncompressedSize64 > uint64(maxTotalBytes-size) {
			return nil, 0, ErrTooLarge
		}
		reader, err := entry.Open()
		if err != nil {
			return nil, 0, ErrInvalid
		}
		image, err := readImage(reader, name)
		reader.Close()
		if err != nil {
			if errors.Is(err, ErrTooLarge) || errors.Is(err, ErrInvalid) {
				return nil, 0, err
			}
			return nil, 0, fmt.Errorf("%w: %s", ErrInvalid, name)
		}
		size += len(image)
		if size > maxTotalBytes {
			return nil, 0, ErrTooLarge
		}
		same, err := existingImage(root, name, image)
		if err != nil {
			return nil, 0, err
		}
		if same {
			skipped++
			continue
		}
		file := path.Join(stage, strconv.Itoa(len(pending)))
		if err := root.WriteFile(file, image, 0o644); err != nil {
			return nil, 0, err
		}
		pending = append(pending, stagedImage{file: file, name: name})
	}
	if len(seen) == 0 {
		return nil, 0, ErrInvalid
	}
	return pending, skipped, nil
}

func existingImage(root *os.Root, name string, image []byte) (bool, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info.Mode().IsRegular() && info.Size() == int64(len(image)) {
		current, err := openImage(root, name)
		if bytes.Equal(current, image) {
			return true, nil
		}
		if err != nil && !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrTooLarge) {
			return false, err
		}
	}
	return false, fmt.Errorf("%w: %s", ErrConflict, name)
}

func publishImages(ctx context.Context, root *os.Root, pending []stagedImage) (err error) {
	linked := 0
	defer func() {
		if err == nil {
			return
		}
		for _, image := range pending[:linked] {
			source, sourceErr := root.Stat(image.file)
			dest, destErr := root.Lstat(image.name)
			if sourceErr == nil && destErr == nil && os.SameFile(source, dest) {
				err = errors.Join(err, root.Remove(image.name))
			}
		}
	}()
	for _, image := range pending {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := root.MkdirAll(path.Dir(image.name), 0o755); err != nil {
			return err
		}
		if err := root.Link(image.file, image.name); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return fmt.Errorf("%w: %s", ErrConflict, image.name)
			}
			return err
		}
		linked++
	}
	return nil
}
