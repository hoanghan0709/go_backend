package server_test

import (
	"archive/zip"
	"bytes"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/han/go-ecommerce/internal/media"
	"github.com/han/go-ecommerce/internal/server"
)

const mediaArchiveEndpoint = "/api/v1/admin/media-archive"

func TestMediaArchiveTransfer(t *testing.T) {
	f := setup(t)
	admin, err := f.jwt.GenerateAccessToken(f.admin.ID)
	requireNoError(t, err)
	learner, err := f.jwt.GenerateAccessToken(f.user.ID)
	requireNoError(t, err)

	source := t.TempDir()
	t.Setenv("DATABASE_PATH", filepath.Join(source, "gorm.db"))
	sourceRouter := server.NewRouter(f.db, f.jwt)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if res := mediaRequest(sourceRouter, "", method, nil); res.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous %s: %d", method, res.Code)
		}
		if res := mediaRequest(sourceRouter, learner, method, nil); res.Code != http.StatusForbidden {
			t.Fatalf("learner %s: %d", method, res.Code)
		}
	}
	if res := mediaRequest(sourceRouter, admin, http.MethodGet, nil); res.Code != http.StatusNotFound {
		t.Fatalf("empty archive: %d", res.Code)
	}

	first := sampleJPEG(t, 1)
	second := sampleJPEG(t, 2)
	for _, name := range []string{"questions/036.jpg", "signs/I.401.jpg", ".import-test/staged.jpg"} {
		file := filepath.Join(source, "media", "gplx", name)
		requireNoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
		requireNoError(t, os.WriteFile(file, first, 0o644))
	}
	hidden := request(t, sourceRouter, "", http.MethodGet, "/media/gplx/.import-test/staged.jpg", nil)
	if hidden.Code != http.StatusNotFound {
		t.Fatalf("staged file was exposed: %d", hidden.Code)
	}
	exported := mediaRequest(sourceRouter, admin, http.MethodGet, nil)
	if exported.Code != http.StatusOK || exported.Header().Get("Content-Type") != "application/zip" ||
		!strings.Contains(exported.Header().Get("Content-Disposition"), "anh-hoc-lieu.zip") {
		t.Fatalf("export: %d %s", exported.Code, exported.Header())
	}
	archive, err := zip.NewReader(bytes.NewReader(exported.Body.Bytes()), int64(exported.Body.Len()))
	requireNoError(t, err)
	if len(archive.File) != 2 || archive.File[0].Name != "questions/036.jpg" || archive.File[1].Name != "signs/I.401.jpg" {
		t.Fatal("export missed relative image paths or included staged files")
	}

	target := t.TempDir()
	t.Setenv("DATABASE_PATH", filepath.Join(target, "gorm.db"))
	targetRouter := server.NewRouter(f.db, f.jwt)
	if res := mediaRequest(targetRouter, admin, http.MethodPost, exported.Body.Bytes()); res.Code != http.StatusCreated ||
		!strings.Contains(res.Body.String(), `"added":2`) {
		t.Fatalf("import: %d %s", res.Code, res.Body)
	}
	if res := mediaRequest(targetRouter, admin, http.MethodPost, exported.Body.Bytes()); res.Code != http.StatusOK ||
		!strings.Contains(res.Body.String(), `"skipped":2`) {
		t.Fatalf("repeat import: %d %s", res.Code, res.Body)
	}
	if res := mediaRequest(targetRouter, admin, http.MethodPost, makeTestZIP(t,
		mediaZIPEntry{"questions/new.jpg", first}, mediaZIPEntry{"questions/036.jpg", second})); res.Code != http.StatusConflict {
		t.Fatalf("conflicting archive: %d %s", res.Code, res.Body)
	}
	if res := request(t, targetRouter, "", http.MethodGet, "/media/gplx/questions/new.jpg", nil); res.Code != http.StatusNotFound {
		t.Fatalf("conflicting archive installed other files: %d", res.Code)
	}
	if res := request(t, targetRouter, "", http.MethodGet, "/media/gplx/questions/036.jpg", nil); res.Code != http.StatusOK ||
		res.Header().Get("Content-Type") != "image/jpeg" || !bytes.Equal(res.Body.Bytes(), first) {
		t.Fatal("public image did not preserve its URL and bytes")
	}
	if res := request(t, targetRouter, "", http.MethodHead, "/media/gplx/signs/I.401.jpg", nil); res.Code != http.StatusOK {
		t.Fatalf("image HEAD: %d", res.Code)
	}
}

func TestMediaArchiveRejectsUnsafeEntries(t *testing.T) {
	f := setup(t)
	token, err := f.jwt.GenerateAccessToken(f.admin.ID)
	requireNoError(t, err)
	target := t.TempDir()
	t.Setenv("DATABASE_PATH", filepath.Join(target, "gorm.db"))
	router := server.NewRouter(f.db, f.jwt)
	image := sampleJPEG(t, 1)

	for _, entry := range []string{"../../outside.jpg", "/outside.jpg", "questions\\outside.jpg", ".private/outside.jpg", "questions/unsafe.svg"} {
		archive := makeTestZIP(t, mediaZIPEntry{"questions/valid.jpg", image}, mediaZIPEntry{entry, image})
		if res := mediaRequest(router, token, http.MethodPost, archive); res.Code != http.StatusBadRequest {
			t.Errorf("unsafe entry %q: %d %s", entry, res.Code, res.Body)
		}
	}
	for _, archive := range [][]byte{
		[]byte("this is not a ZIP"),
		makeTestZIP(t, mediaZIPEntry{"questions/bad.jpg", []byte("<script>not an image</script>")}),
		makeTestZIP(t, mediaZIPEntry{"questions/valid.jpg", image}, mediaZIPEntry{"questions/valid.jpg", image}),
	} {
		if res := mediaRequest(router, token, http.MethodPost, archive); res.Code != http.StatusBadRequest {
			t.Errorf("invalid image archive: %d %s", res.Code, res.Body)
		}
	}
	oversize := httptest.NewRequest(http.MethodPost, mediaArchiveEndpoint, nil)
	oversize.ContentLength = media.MaxZIPBytes + 1
	oversize.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, oversize)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversize ZIP: %d", response.Code)
	}
	if _, err := os.Stat(filepath.Join(target, "media", "gplx", "questions", "valid.jpg")); !os.IsNotExist(err) {
		t.Fatal("invalid import left a public image")
	}
	if _, err := os.Stat(filepath.Join(target, "outside.jpg")); !os.IsNotExist(err) {
		t.Fatal("archive escaped the configured image directory")
	}
}

func mediaRequest(router http.Handler, token, method string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, mediaArchiveEndpoint, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/zip")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	return response
}

func sampleJPEG(t *testing.T, size int) []byte {
	t.Helper()
	var output bytes.Buffer
	requireNoError(t, jpeg.Encode(&output, image.NewRGBA(image.Rect(0, 0, size, size)), nil))
	return output.Bytes()
}

type mediaZIPEntry struct {
	name    string
	content []byte
}

func makeTestZIP(t *testing.T, entries ...mediaZIPEntry) []byte {
	t.Helper()
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	for _, file := range entries {
		header := &zip.FileHeader{Name: file.name, Method: zip.Store}
		header.SetMode(0o644)
		entry, err := archive.CreateHeader(header)
		requireNoError(t, err)
		_, err = entry.Write(file.content)
		requireNoError(t, err)
	}
	requireNoError(t, archive.Close())
	return output.Bytes()
}
