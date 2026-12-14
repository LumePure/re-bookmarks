package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/waangzh/re-bookmarks/backend/internal/classifier"
	"github.com/waangzh/re-bookmarks/backend/internal/domain"
	"github.com/waangzh/re-bookmarks/backend/internal/jobs"
)

const maxRequestBodyBytes = 1024 * 1024

type URLValidator interface {
	Validate(ctx context.Context, rawURL string) error
}

type BatchRunner interface {
	RunBatch(ctx context.Context, jobID string, limit int) (int, error)
}

type ClassificationStrategy interface {
	Classify(ctx context.Context, inputs []classifier.Input, options classifier.Options) ([]classifier.Result, error)
}

type Server struct {
	store      jobs.Store
	runner     BatchRunner
	validator  URLValidator
	classifier ClassificationStrategy
	token      string
}

func NewServer(store jobs.Store, runner BatchRunner, validator URLValidator, classificationStrategy ClassificationStrategy, token string) *Server {
	return &Server{store: store, runner: runner, validator: validator, classifier: classificationStrategy, token: token}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.Handle("POST /v1/jobs", s.requireToken(http.HandlerFunc(s.handleCreateJob)))
	mux.Handle("GET /v1/jobs/{jobID}", s.requireToken(http.HandlerFunc(s.handleGetJob)))
	mux.Handle("POST /v1/jobs/{jobID}/run", s.requireToken(http.HandlerFunc(s.handleRunJob)))
	mux.Handle("POST /v1/classify", s.requireToken(http.HandlerFunc(s.handleClassify)))
	return mux
}

func (s *Server) handleClassify(w http.ResponseWriter, request *http.Request) {
	if s.classifier == nil {
		writeError(w, http.StatusServiceUnavailable, "classification provider is not configured")
		return
	}
	var body struct {
		Inputs  []classifier.Input `json:"inputs"`
		Options classifier.Options `json:"options"`
	}
	if err := decodeBody(w, request, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request")
		return
	}
	if err := validateClassificationInputs(body.Inputs); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	results, err := s.classifier.Classify(request.Context(), body.Inputs, body.Options)
	if err != nil {
		writeError(w, http.StatusBadGateway, "classification provider failed")
		return
	}
	writeResponse(w, http.StatusOK, map[string]any{"results": results})
}

func validateClassificationInputs(inputs []classifier.Input) error {
	if len(inputs) < 1 || len(inputs) > 300 {
		return errors.New("inputs must contain between 1 and 300 items")
	}
	seen := make(map[string]struct{}, len(inputs))
	for index, input := range inputs {
		if input.ID == "" || len(input.ID) > 256 {
			return fmt.Errorf("input %d has an invalid id", index)
		}
		if _, exists := seen[input.ID]; exists {
			return fmt.Errorf("input %d has a duplicate id", index)
		}
		seen[input.ID] = struct{}{}
		if len(input.Title) > 1000 || len(input.Domain) > 253 || len(input.Path) > 4096 || len(input.SanitizedURL) > 8192 {
			return fmt.Errorf("input %d exceeds field limits", index)
		}
	}
	return nil
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeResponse(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleCreateJob(w http.ResponseWriter, request *http.Request) {
	var body struct {
		Bookmarks []domain.Bookmark `json:"bookmarks"`
	}
	if err := decodeBody(w, request, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request")
		return
	}
	if err := s.validateBookmarks(request.Context(), body.Bookmarks); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	job, err := s.store.CreateJob(request.Context(), body.Bookmarks)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create job")
		return
	}
	writeResponse(w, http.StatusAccepted, job)
}

func (s *Server) handleGetJob(w http.ResponseWriter, request *http.Request) {
	snapshot, err := s.store.GetJob(request.Context(), request.PathValue("jobID"))
	if errors.Is(err, jobs.ErrJobNotFound) {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load job")
		return
	}
	writeResponse(w, http.StatusOK, snapshot)
}

func (s *Server) handleRunJob(w http.ResponseWriter, request *http.Request) {
	jobID := request.PathValue("jobID")
	if _, err := s.store.GetJob(request.Context(), jobID); errors.Is(err, jobs.ErrJobNotFound) {
		writeError(w, http.StatusNotFound, "job not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load job")
		return
	}

	var body struct {
		Limit int `json:"limit"`
	}
	if request.ContentLength != 0 {
		if err := decodeBody(w, request, &body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON request")
			return
		}
	}
	if body.Limit == 0 {
		body.Limit = 20
	}
	if body.Limit < 1 || body.Limit > 100 {
		writeError(w, http.StatusBadRequest, "limit must be between 1 and 100")
		return
	}
	processed, err := s.runner.RunBatch(request.Context(), jobID, body.Limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not run job batch")
		return
	}
	writeResponse(w, http.StatusOK, map[string]int{"processed": processed})
}

func (s *Server) validateBookmarks(ctx context.Context, bookmarks []domain.Bookmark) error {
	if len(bookmarks) < 1 || len(bookmarks) > 300 {
		return errors.New("bookmarks must contain between 1 and 300 items")
	}
	seen := make(map[string]struct{}, len(bookmarks))
	for index, bookmark := range bookmarks {
		if bookmark.ID == "" || len(bookmark.ID) > 256 {
			return fmt.Errorf("bookmark %d has an invalid id", index)
		}
		if _, exists := seen[bookmark.ID]; exists {
			return fmt.Errorf("bookmark %d has a duplicate id", index)
		}
		seen[bookmark.ID] = struct{}{}
		if len(bookmark.Title) > 1000 || len(bookmark.URL) > 8192 || len(bookmark.Path) > 16 {
			return fmt.Errorf("bookmark %d exceeds field limits", index)
		}
		for _, part := range bookmark.Path {
			if len(part) > 256 {
				return fmt.Errorf("bookmark %d path exceeds field limits", index)
			}
		}
		if err := s.validator.Validate(ctx, bookmark.URL); err != nil {
			return fmt.Errorf("bookmark %d URL is not allowed", index)
		}
	}
	return nil
}

func (s *Server) requireToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		provided := request.Header.Get("X-Remarks-Token")
		if s.token == "" || len(provided) != len(s.token) || subtle.ConstantTimeCompare([]byte(provided), []byte(s.token)) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next.ServeHTTP(w, request)
	})
}

func decodeBody(w http.ResponseWriter, request *http.Request, target any) error {
	request.Body = http.MaxBytesReader(w, request.Body, maxRequestBodyBytes)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request contains multiple JSON values")
	}
	return nil
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeResponse(w, status, map[string]string{"error": strings.TrimSpace(message)})
}

func writeResponse(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
