// ==========================================================================================
// HTTP routes and handlers for the Kubeview API
// ==========================================================================================

package main

import (
	"errors"
	"io/fs"
	"log"
	"net/http"
	"regexp"
	"strconv"

	"github.com/benc-uk/go-rest-api/pkg/problem"
	kubeview "github.com/benc-uk/kubeview"
	"github.com/go-chi/chi/v5"
)

// All application routes are defined here
func (s *KubeviewAPI) AddRoutes(r *chi.Mux) {
	// Create a sub-filesystem rooted at the "frontend" directory within the embedded FS
	frontendFS, err := fs.Sub(kubeview.FrontendFS, "frontend")
	if err != nil {
		log.Fatalf("💥 Failed to create sub-filesystem for embedded frontend dir: %v", err)
	}

	// Serve the index.html file from the embedded frontend folder
	r.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		index, err := fs.ReadFile(frontendFS, "index.html")
		if err != nil {
			http.Error(w, "index.html not found", http.StatusNotFound)
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	})

	// Serve the embedded frontend folder, which contains static files, JS, CSS, images, etc.
	// This is how the frontend is served, it's just static files embedded in the binary
	r.HandleFunc("/public/*", func(w http.ResponseWriter, r *http.Request) {
		http.StripPrefix("/public/", http.FileServer(http.FS(frontendFS))).ServeHTTP(w, r)
	})

	// Special route for SSE streaming events to connected clients
	r.HandleFunc("/updates", s.handleSSE)

	// REST API routes
	r.Get("/api/namespaces", s.handleNamespaceList)
	r.Get("/api/fetch/{namespace}", s.handleFetchData)
	r.Get("/api/logs/{namespace}/{podname}", s.handlePodLogs)
}

// Establish the SSE connection for streaming updates each client
func (s *KubeviewAPI) handleSSE(w http.ResponseWriter, r *http.Request) {
	clientID := r.URL.Query().Get("clientID")
	if clientID == "" {
		http.Error(w, "clientID is required", http.StatusBadRequest)
		return
	}

	err := s.eventBroker.Stream(clientID, w, *r)
	if err != nil {
		log.Fatalln("💥 Error in SSE broker stream:", err)
		return
	}
}

// Get the list of namespaces from the Kubernetes cluster
// This the first endpoint that the frontend will call to get the list of namespaces
// It also returns the cluster host, version, and build info
func (s *KubeviewAPI) handleNamespaceList(w http.ResponseWriter, r *http.Request) {
	log.Println("🔍 Fetching list of namespaces")

	var namespaces []string

	var err error

	if s.config.SingleNamespace != "" {
		// If SingleNamespace is set, we only return that namespace
		namespaces = []string{s.config.SingleNamespace}
	} else {
		namespaces, err = s.kubeService.GetNamespaces()
		if err != nil {
			problem.Wrap(500, r.RequestURI, "namespaces", err).Send(w)
			return
		}

		// Remove namespaces that are in the filter, filter is a regex
		if s.config.NameSpaceFilter != "" {
			filteredNamespaces := make([]string, 0, len(namespaces))

			for _, ns := range namespaces {
				if matched, err := regexp.MatchString(s.config.NameSpaceFilter, ns); !matched && err == nil {
					filteredNamespaces = append(filteredNamespaces, ns)
				}
			}

			if len(filteredNamespaces) == 0 {
				problem.Wrap(500, r.RequestURI, "no namespaces found",
					errors.New("no namespaces match the filter")).Send(w)

				return
			}

			namespaces = filteredNamespaces
		}
	}

	res := NamespaceListResult{
		ClusterHost: s.kubeService.ClusterHost,
		Namespaces:  namespaces,
		Version:     s.Version,
		BuildInfo:   s.BuildInfo,
		Mode:        s.kubeService.Mode,
	}

	s.ReturnJSON(w, res)
}

// Return the resources for a specific namespace
func (s *KubeviewAPI) handleFetchData(w http.ResponseWriter, r *http.Request) {
	ns := chi.URLParam(r, "namespace")

	clientID := r.URL.Query().Get("clientID")

	if clientID == "" {
		http.Error(w, "clientID is required", http.StatusBadRequest)
		return
	}

	log.Printf("🍵 Fetching resources in %s", strconv.Quote(ns))

	// Check single namespace mode
	if s.config.SingleNamespace != "" && ns != s.config.SingleNamespace {
		problem.Wrap(403, r.RequestURI, "single namespace mode",
			errors.New("only namespace permitted is:"+s.config.SingleNamespace)).Send(w)

		return
	}

	// Check namespace filter
	if s.config.NameSpaceFilter != "" {
		if matched, err := regexp.MatchString(s.config.NameSpaceFilter, ns); matched || err != nil {
			problem.Wrap(403, r.RequestURI, "namespace filter",
				errors.New("namespace does not match the filter")).Send(w)

			return
		}
	}

	exists := s.kubeService.CheckNamespaceExists(ns)
	if !exists {
		problem.Wrap(404, r.RequestURI, "namespace not found", errors.New("namespace does not exist")).Send(w)
		return
	}

	// Critical: Puts the client in the correct SSE group for this namespace
	// Events are sent to this group, so the client will receive updates ONLY for this namespace
	s.eventBroker.RemoveFromAllGroups(clientID)
	s.eventBroker.AddToGroup(clientID, ns)

	data, err := s.kubeService.FetchNamespace(ns)
	if err != nil {
		problem.Wrap(500, r.RequestURI, "fetch data", err).Send(w)
		return
	}

	s.ReturnJSON(w, data)
}

// Pull logs for a specific pod in a namespace
func (s *KubeviewAPI) handlePodLogs(w http.ResponseWriter, r *http.Request) {
	if !s.config.EnablePodLogs {
		s.ReturnText(w, "Viewing logs has been disabled by the administrator")
		return
	}

	ns := chi.URLParam(r, "namespace")
	podName := chi.URLParam(r, "podname")

	// Check single namespace mode for pod logs
	if s.config.SingleNamespace != "" && ns != s.config.SingleNamespace {
		problem.Wrap(403, r.RequestURI, "single namespace mode",
			errors.New("only namespace permitted is:"+s.config.SingleNamespace)).Send(w)

		return
	}

	// Check namespace filter for pod logs
	if s.config.NameSpaceFilter != "" {
		if matched, err := regexp.MatchString(s.config.NameSpaceFilter, ns); matched || err != nil {
			problem.Wrap(403, r.RequestURI, "namespace filter",
				errors.New("namespace does not match the filter")).Send(w)

			return
		}
	}

	count := r.URL.Query().Get("max")
	if count == "" {
		count = "100" // Default to 100 lines if not specified
	}

	logCount, err := strconv.Atoi(count)
	if err != nil {
		problem.Wrap(400, r.RequestURI, "invalid log count", err).Send(w)
		return
	}

	logs, err := s.kubeService.GetPodLogs(ns, podName, logCount)
	if err != nil {
		// Note: We don't send a problem response here, as we want to return something even if there's an error
		// This is more graceful as the pod might not be in a state to fetch logs
		logs = "Error fetching logs: " + err.Error()
	}

	s.ReturnText(w, logs)
}
