package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	diagsvc "streampass/backend/internal/application/diag"
	"streampass/backend/internal/domain/diag"
	httpx "streampass/backend/internal/infrastructure/http"
	"streampass/backend/internal/infrastructure/http/middleware"
	apperrors "streampass/shared/errors"
)

type DiagHandler struct {
	svc *diagsvc.Service
}

func NewDiagHandler(svc *diagsvc.Service) *DiagHandler {
	return &DiagHandler{svc: svc}
}

type diagBatchRequest struct {
	Consent bool            `json:"consent"`
	Events  json.RawMessage `json:"events"`
}

func (h *DiagHandler) RecordBatch(w http.ResponseWriter, r *http.Request) {
	if _, ok := middleware.UserIDFromContext(r.Context()); !ok {
		httpx.WriteError(w, httpx.ErrUnauthenticated())
		return
	}
	var req diagBatchRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	// Previous clients sent events without an explicit opt-in.
	if !req.Consent {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var samples []diag.Sample
	if err := json.Unmarshal(req.Events, &samples); err != nil {
		httpx.WriteError(w, apperrors.New(apperrors.CodeInvalidInput, "invalid diagnostic samples"))
		return
	}
	if err := h.svc.RecordBatch(r.Context(), samples); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *DiagHandler) ListAdmin(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := h.svc.List(r.Context(), limit)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, list)
}

func (h *DiagHandler) RunRetention(ctx context.Context) {
	h.svc.RunRetention(ctx)
}
