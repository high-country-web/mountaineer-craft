package worker

import (
	"crypto/subtle"
	"encoding/json"
	"log"
	"net/http"
)

func Handler(token string, b *Backup, s *StorageScanner) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200); w.Write([]byte("ok")) })
	mux.HandleFunc("/world-backup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			jsonResponse(w, 200, b.Snapshot())
			return
		}
		if r.Method != "POST" {
			w.Header().Set("Allow", "GET, POST")
			w.WriteHeader(405)
			return
		}
		immediate := r.URL.Query().Get("immediate")
		if immediate != "" && immediate != "true" && immediate != "false" {
			jsonResponse(w, 400, map[string]string{"error": "invalid_backup_mode"})
			return
		}
		progress, status, err := b.Start(immediate == "true")
		if err != nil {
			if status == 503 {
				log.Printf("[ERROR] Accept backup: %s", b.errorDetails(err))
			}
			code := "backup_running"
			if status == 503 {
				code = "backup_unavailable"
			}
			jsonResponse(w, status, map[string]string{"error": code})
			return
		}
		jsonResponse(w, status, progress)
	})
	mux.HandleFunc("/storage", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			w.Header().Set("Allow", "GET")
			w.WriteHeader(405)
			return
		}
		jsonResponse(w, 200, s.Snapshot())
	})
	mux.HandleFunc("/storage/scan", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(405)
			return
		}
		if !s.Configured() {
			jsonResponse(w, 503, map[string]string{"error": "storage_not_configured"})
			return
		}
		started, err := s.Start()
		if err != nil {
			log.Printf("[ERROR] Accept storage scan (%T)", err)
			jsonResponse(w, 503, map[string]string{"error": "storage_unavailable"})
			return
		}
		if !started {
			jsonResponse(w, 409, map[string]string{"error": "scan_running_or_cooling_down"})
			return
		}
		jsonResponse(w, 202, s.Snapshot())
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path != "/health" && (token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1) {
			jsonResponse(w, 403, map[string]string{"error": "access_required"})
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func jsonResponse(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}
