package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"
)

var (
	startTime = time.Now()
	replicaID = newID()
	nodeID    = getEnv("NODE_ID", "local-node")
)

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		log.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func writeJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(data)
}

func main() {
	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"status": "healthy"})
	})

	http.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"replica_id": replicaID,
			"node_id":    nodeID,
			"status":     "running",
			"started_at": startTime.UTC(),
			"uptime":     time.Since(startTime).String(),
		})
	})

	addr := ":8080"
	log.Printf("Workload %s started on %s", replicaID, addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}
