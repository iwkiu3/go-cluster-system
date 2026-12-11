package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type StartRequest struct {
	ReplicaID string `json:"replica_id"`
	Image     string `json:"image"`
	NodeID    string `json:"node_id"`
	HostPort  int    `json:"host_port"`
}

var idPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,62}$`)

func runDocker(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "docker", args...)
	output, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(output)), err
}

func authorized(r *http.Request) bool {
	token := os.Getenv("AGENT_TOKEN")
	if token == "" {
		token = "dev-token"
	}
	return r.Header.Get("Authorization") == "Bearer "+token
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func main() {
	nodeID := os.Getenv("NODE_ID")
	if nodeID == "" {
		nodeID = "local-node"
	}

	http.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":  "healthy",
			"node_id": nodeID,
		})
	})

	http.HandleFunc("POST /replicas", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var req StartRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
			return
		}

		if !idPattern.MatchString(req.ReplicaID) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid replica_id"})
			return
		}
		if req.Image == "" {
			req.Image = "cluster-workload:dev"
		}
		if req.NodeID == "" {
			req.NodeID = nodeID
		}
		if req.HostPort < 18000 || req.HostPort > 18999 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "host_port must be between 18000 and 18999"})
			return
		}

		name := "replica-" + req.ReplicaID
		output, err := runDocker(
			"run", "-d",
			"--name", name,
			"-p", strconv.Itoa(req.HostPort)+":8080",
			"-e", "NODE_ID="+req.NodeID,
			req.Image,
		)
		if err != nil {
			log.Printf("docker run failed: %s", output)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to start replica", "details": output})
			return
		}

		writeJSON(w, http.StatusCreated, map[string]string{
			"replica_id": req.ReplicaID,
			"container_id": output,
			"node_id": req.NodeID,
			"status": "running",
			"url": fmt.Sprintf("http://localhost:%d", req.HostPort),
		})
	})

	http.HandleFunc("DELETE /replicas/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}

		id := r.PathValue("id")
		if !idPattern.MatchString(id) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid replica_id"})
			return
		}

		output, err := runDocker("rm", "-f", "replica-"+id)
		if err != nil {
			log.Printf("docker rm failed: %s", output)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to remove replica", "details": output})
			return
		}

		writeJSON(w, http.StatusOK, map[string]string{
			"replica_id": id,
			"status": "removed",
		})
	})

	addr := ":8081"
	log.Printf("Agent for node %s listening on %s", nodeID, addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}
