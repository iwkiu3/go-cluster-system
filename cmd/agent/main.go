package main

import (
	"bytes"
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

var (
	idPattern  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,62}$`)
	httpClient = &http.Client{Timeout: 5 * time.Second}
)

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

// Регистрация агента в контроллере
func registerAgent(controllerURL, nodeID string) {
	body, _ := json.Marshal(map[string]string{
		"node_id": nodeID,
		"url":     "http://localhost:8081",
	})

	for {
		resp, err := httpClient.Post(
			controllerURL+"/agents/register",
			"application/json",
			bytes.NewReader(body),
		)

		if err == nil {
			if resp.StatusCode == http.StatusCreated {
				resp.Body.Close()
				log.Printf("Agent registered: node=%s", nodeID)
				return
			}
			log.Printf("Registration rejected: HTTP %d", resp.StatusCode)
			resp.Body.Close()
		} else {
			log.Printf("Registration failed: %v", err)
		}

		time.Sleep(5 * time.Second)
	}
}

// Отправка heartbeat контроллеру
func sendHeartbeat(controllerURL, nodeID string) {
	body, _ := json.Marshal(map[string]string{
		"node_id": nodeID,
	})

	req, err := http.NewRequest(
		http.MethodPost,
		controllerURL+"/agents/heartbeat",
		bytes.NewReader(body),
	)
	if err != nil {
		log.Printf("Heartbeat request error: %v", err)
		return
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		log.Printf("Heartbeat failed: %v", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf("Heartbeat rejected: HTTP %d", resp.StatusCode)
		return
	}

	log.Printf("Heartbeat sent: node=%s", nodeID)
}

// Периодическая отправка heartbeat
func startHeartbeat(controllerURL, nodeID string) {
	go func() {
		sendHeartbeat(controllerURL, nodeID)

		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()

		for range ticker.C {
			sendHeartbeat(controllerURL, nodeID)
		}
	}()
}

func main() {
	nodeID := os.Getenv("NODE_ID")
	if nodeID == "" {
		nodeID = "node-1"
	}

	controllerURL := os.Getenv("CONTROLLER_URL")
	if controllerURL == "" {
		controllerURL = "http://localhost:8082"
	}
	controllerURL = strings.TrimRight(controllerURL, "/")

	// Проверка агента
	http.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":  "healthy",
			"node_id": nodeID,
		})
	})

	// Список запущенных реплик
	http.HandleFunc("GET /replicas", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{
				"error": "unauthorized",
			})
			return
		}

		output, err := runDocker(
			"ps",
			"--filter", "name=replica-",
			"--format", "{{.Names}}",
		)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error": "failed to list replicas",
			})
			return
		}

		replicas := strings.Fields(output)
		for i, name := range replicas {
			replicas[i] = strings.TrimPrefix(name, "replica-")
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"replicas": replicas,
			"node_id":  nodeID,
		})
	})
	// Запуск реплики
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
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error":   "failed to start replica",
				"details": output,
			})
			return
		}

		writeJSON(w, http.StatusCreated, map[string]any{
			"replica_id":   req.ReplicaID,
			"container_id": output,
			"node_id":      req.NodeID,
			"status":       "running",
			"url":          fmt.Sprintf("http://localhost:%d", req.HostPort),
		})
	})

	// Остановка реплики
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
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error":   "failed to remove replica",
				"details": output,
			})
			return
		}

		writeJSON(w, http.StatusOK, map[string]string{
			"replica_id": id,
			"status":     "removed",
		})
	})

	addr := ":8081"

	// Запускаем периодический heartbeat

	go registerAgent(controllerURL, nodeID)
	startHeartbeat(controllerURL, nodeID)

	log.Printf("Agent for node %s listening on %s", nodeID, addr)
	log.Printf("Controller URL: %s", controllerURL)

	log.Fatal(http.ListenAndServe(addr, nil))
}
