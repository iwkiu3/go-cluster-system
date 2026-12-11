package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"sync"
	"time"
)

type Agent struct {
	NodeID string `json:"node_id"`
	URL    string `json:"url"`
}

type StartRequest struct {
	ReplicaID string `json:"replica_id"`
	Image     string `json:"image"`
	NodeID    string `json:"node_id"`
	HostPort  int    `json:"host_port"`
}

var (
	mu     sync.RWMutex
	agents = make(map[string]Agent)
	client = &http.Client{Timeout: 65 * time.Second}
)

func writeJSON(w http.ResponseWriter, code int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(data)
}

func main() {
	http.HandleFunc("POST /agents/register", func(w http.ResponseWriter, r *http.Request) {
		var agent Agent
		if err := json.NewDecoder(r.Body).Decode(&agent); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
			return
		}
		if agent.NodeID == "" || agent.URL == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "node_id and url are required"})
			return
		}

		mu.Lock()
		agents[agent.NodeID] = agent
		mu.Unlock()

		writeJSON(w, http.StatusCreated, map[string]string{
			"status":  "registered",
			"node_id": agent.NodeID,
		})
	})

	http.HandleFunc("GET /agents", func(w http.ResponseWriter, r *http.Request) {
		mu.RLock()
		result := make([]Agent, 0, len(agents))
		for _, agent := range agents {
			result = append(result, agent)
		}
		mu.RUnlock()
		writeJSON(w, http.StatusOK, result)
	})

	http.HandleFunc("POST /replicas/start", func(w http.ResponseWriter, r *http.Request) {
		var req StartRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
			return
		}

		mu.RLock()
		agent, ok := agents[req.NodeID]
		mu.RUnlock()
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "agent not registered"})
			return
		}

		body, _ := json.Marshal(req)
		request, err := http.NewRequest(http.MethodPost, agent.URL+"/replicas", bytes.NewReader(body))
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer dev-token")

		response, err := client.Do(request)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		defer response.Body.Close()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(response.StatusCode)
		_, _ = io.Copy(w, response.Body)
	})

	http.HandleFunc("DELETE /replicas/{id}", func(w http.ResponseWriter, r *http.Request) {
		nodeID := r.URL.Query().Get("node_id")
		mu.RLock()
		agent, ok := agents[nodeID]
		mu.RUnlock()
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "agent not registered"})
			return
		}

		request, err := http.NewRequest(
			http.MethodDelete,
			agent.URL+"/replicas/"+r.PathValue("id"),
			nil,
		)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		request.Header.Set("Authorization", "Bearer dev-token")

		response, err := client.Do(request)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		defer response.Body.Close()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(response.StatusCode)
		_, _ = io.Copy(w, response.Body)
	})

	log.Println("Controller listening on :8082")
	log.Fatal(http.ListenAndServe(":8082", nil))
}
