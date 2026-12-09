package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/han/go-ecommerce/internal/server"
)

type apiEnvelope struct {
	StatusCode int             `json:"status_code"`
	Status     json.RawMessage `json:"status"`
	Code       json.RawMessage `json:"code"`
	Data       json.RawMessage `json:"data"`
	Message    string          `json:"message"`
	Errors     json.RawMessage `json:"errors"`
}

func readEnvelope(t *testing.T, res *httptest.ResponseRecorder, status int) apiEnvelope {
	t.Helper()
	if res.Code != status {
		t.Fatalf("expected %d, got %d: %s", status, res.Code, res.Body)
	}
	if status == http.StatusNoContent {
		if res.Body.Len() != 0 {
			t.Fatalf("204 response has a body: %s", res.Body)
		}
		return apiEnvelope{}
	}
	var envelope apiEnvelope
	requireNoError(t, json.Unmarshal(res.Body.Bytes(), &envelope))
	if envelope.StatusCode != status || envelope.Status != nil || envelope.Code != nil || len(envelope.Data) == 0 {
		t.Fatalf("invalid API response: %s", res.Body)
	}
	return envelope
}

func decodeBody(t *testing.T, res *httptest.ResponseRecorder, status int, out any) {
	t.Helper()
	envelope := readEnvelope(t, res, status)
	if out != nil {
		requireNoError(t, json.Unmarshal(envelope.Data, out))
	}
}

func decodeEnvelope(t *testing.T, res *httptest.ResponseRecorder, status int, out any) {
	t.Helper()
	readEnvelope(t, res, status)
	requireNoError(t, json.Unmarshal(res.Body.Bytes(), out))
}

func TestCommonResponseForProgressAndErrors(t *testing.T) {
	f := setup(t)
	router := server.NewRouter(f.db, f.jwt)
	token, err := f.jwt.GenerateAccessToken(f.user.ID)
	requireNoError(t, err)

	res := request(t, router, token, http.MethodGet, "/api/v1/practice/wrong-questions", nil)
	if data := readEnvelope(t, res, http.StatusOK).Data; string(data) != "[]" {
		t.Fatalf("expected empty question list, got %s", data)
	}
	res = request(t, router, token, http.MethodGet, "/api/v1/progress/activity", nil)
	var activity struct {
		Days []json.RawMessage `json:"days"`
	}
	decodeBody(t, res, http.StatusOK, &activity)
	if len(activity.Days) == 0 {
		t.Fatal("missing daily activity in data.days")
	}
	res = request(t, router, token, http.MethodGet, "/api/v1/progress", nil)
	var progress struct {
		Total int `json:"total_questions"`
	}
	decodeBody(t, res, http.StatusOK, &progress)
	if progress.Total != len(f.questions) {
		t.Fatalf("wrong question total in data: %d", progress.Total)
	}

	res = request(t, router, "", http.MethodGet, "/api/v1/progress/activity", nil)
	failure := readEnvelope(t, res, http.StatusUnauthorized)
	if string(failure.Data) != "null" || failure.Message == "" {
		t.Fatalf("missing auth error fields: %s", res.Body)
	}
	res = request(t, router, "", http.MethodPost, "/auth/register", map[string]string{"email": "invalid"})
	failure = readEnvelope(t, res, http.StatusBadRequest)
	if string(failure.Data) != "null" || len(failure.Errors) == 0 {
		t.Fatalf("missing validation details: %s", res.Body)
	}
}
