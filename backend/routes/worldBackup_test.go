package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestBackupControlForwardsImmediateMode(t *testing.T) {
	for _, mode := range []string{"", "false", "true", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if (r.URL.Query().Get("immediate") == "true") != (mode == "true") || r.Header.Get("Authorization") != "Bearer test-token" {
					t.Error("worker mode or authentication lost")
				}
				w.WriteHeader(http.StatusAccepted)
				w.Write([]byte(`{"configured":true,"running":true,"phase":"checking"}`))
			}))
			defer worker.Close()
			b := &backupControl{endpoint: worker.URL, token: "test-token", client: worker.Client()}
			router := gin.New()
			router.POST("/world-backup", b.handle)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest("POST", "/world-backup?immediate="+mode, nil))
			if mode == "invalid" {
				if w.Code != 400 || calls != 0 {
					t.Fatal("invalid mode reached worker")
				}
			} else if w.Code != 202 || calls != 1 {
				t.Fatal(w.Code, w.Body.String(), calls)
			}
		})
	}
}
