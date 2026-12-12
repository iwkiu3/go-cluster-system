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
	NodeID   string    `json:"node_id"`
	URL      string    `json:"url"`
	LastSeen time.Time `json:"last_seen"`
	Status   string    `json:"status"`
}

type Heartbeat struct {
	NodeID string `json:"node_id"`
}

type StartRequest struct {
	ReplicaID string `json:"replica_id"`
	Image     string `json:"image"`
	NodeID    string `json:"node_id"`
	HostPort  int    `json:"host_port"`
}

var (
	mu              sync.RWMutex
	agents          = make(map[string]Agent)
	desiredReplicas = make(map[string]StartRequest)
	client          = &http.Client{Timeout: 65 * time.Second}
	timeout         = 15 * time.Second
)

func writeJSON(w http.ResponseWriter, code int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(data)
}

func main() {
	// Регистрация агента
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

		agent.LastSeen = time.Now()
		agent.Status = "ONLINE"

		mu.Lock()
		agents[agent.NodeID] = agent
		mu.Unlock()

		writeJSON(w, http.StatusCreated, map[string]string{
			"status":  "registered",
			"node_id": agent.NodeID,
		})
	})

	// Приём heartbeat
	http.HandleFunc("POST /agents/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		var hb Heartbeat
		if err := json.NewDecoder(r.Body).Decode(&hb); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
			return
		}

		mu.Lock()
		agent, ok := agents[hb.NodeID]
		if ok {
			agent.LastSeen = time.Now()
			agent.Status = "ONLINE"
			agents[hb.NodeID] = agent
		}
		mu.Unlock()

		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "agent not registered"})
			return
		}

		writeJSON(w, http.StatusOK, map[string]string{"status": "heartbeat received"})
	})

	// Список агентов с проверкой времени последнего сигнала
	http.HandleFunc("GET /agents", func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()

		mu.Lock()
		result := make([]Agent, 0, len(agents))
		for id, agent := range agents {
			if now.Sub(agent.LastSeen) > timeout {
				agent.Status = "OFFLINE"
			} else {
				agent.Status = "ONLINE"
			}
			agents[id] = agent
			result = append(result, agent)
		}
		mu.Unlock()

		writeJSON(w, http.StatusOK, result)
	})

	// Запуск реплики через агента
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
		request, err := http.NewRequest(
			http.MethodPost,
			agent.URL+"/replicas",
			bytes.NewReader(body),
		)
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
		if response.StatusCode >= 200 && response.StatusCode < 300 {
			mu.Lock()
			desiredReplicas[req.ReplicaID] = req
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(response.StatusCode)
		_, _ = io.Copy(w, response.Body)
	})

	// Удаление реплики через агента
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

	log.Println("Controller with heartbeat listening on :8082")
	log.Fatal(http.ListenAndServe(":8082", nil))
}
