package server

import (
	"net/http/httptest"
	"testing"
)

func TestWeatherQueryRejectsInvalidRangesBeforeDatabaseRead(t *testing.T) {
	handler := New(nil)
	for _, query := range []string{"from=2025-02-30&to=2025-03-01", "from=2025-02-01&to=2025-01-01", "from=2020-01-01&to=2026-01-01"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", "/api/ssa-data?kind=weather&"+query, nil))
		if response.Code != 400 {
			t.Fatalf("%s: HTTP %d", query, response.Code)
		}
	}
}
