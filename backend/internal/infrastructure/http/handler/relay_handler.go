package handler

import (
	"net/http"
	"time"

	"streampass/backend/internal/application/billing"
	relaysvc "streampass/backend/internal/application/relay"
	relaydomain "streampass/backend/internal/domain/relay"
	httpx "streampass/backend/internal/infrastructure/http"
	"streampass/backend/internal/infrastructure/http/middleware"
	"streampass/shared/region"
)

type RelayHandler struct {
	svc     *relaysvc.Service
	billing *billing.Service
	access  *relaysvc.Access
}

func NewRelayHandler(svc *relaysvc.Service, billingService *billing.Service, access *relaysvc.Access) *RelayHandler {
	return &RelayHandler{svc: svc, billing: billingService, access: access}
}

type serverDTO struct {
	ID               string  `json:"id"`
	Region           string  `json:"region"`
	RegionName       string  `json:"region_name"`
	Host             string  `json:"host"`
	Port             int     `json:"port"`
	Healthy          bool    `json:"healthy"`
	LoadRatio        float64 `json:"load_ratio"`
	RTTMillis        int     `json:"rtt_ms"`
	ConnectionConfig string  `json:"connection_config"`
}

func toServerDTO(s relaydomain.Server) serverDTO {
	code := region.Normalize(string(s.Region))
	return serverDTO{
		ID:               string(s.ID),
		Region:           code,
		RegionName:       region.LabelOf(code),
		Host:             s.Host,
		Port:             s.Port,
		Healthy:          s.Healthy,
		LoadRatio:        s.LoadRatio,
		RTTMillis:        s.RTTMillis,
		ConnectionConfig: s.ConnectionConfig,
	}
}

func (h *RelayHandler) ListAvailable(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.ErrUnauthenticated())
		return
	}
	entitlement, err := h.billing.GetSubscription(r.Context(), userID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	filter := r.URL.Query().Get("region")
	servers, err := h.svc.ListAvailable(r.Context(), filter)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	dtos := make([]serverDTO, len(servers))
	var credential string
	if h.access != nil && entitlement.AccessAllowed && len(servers) > 0 {
		credential, err = h.access.Credential(r.Context(), userID)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
	}
	for i, s := range servers {
		dtos[i] = toServerDTO(s)
		if !entitlement.AccessAllowed {
			dtos[i].ConnectionConfig = ""
		} else if h.access != nil && s.ConnectionConfig != "" {
			dtos[i].ConnectionConfig, err = relaysvc.PersonalURI(s.ConnectionConfig, userID, credential)
			if err != nil {
				dtos[i].ConnectionConfig = ""
				dtos[i].Healthy = false
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, dtos)
}

// Authenticate handles the Hysteria HTTP callback on the private listener.
func (h *RelayHandler) Authenticate(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Auth string `json:"auth"`
	}
	if h.access == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if err := httpx.DecodeJSON(r, &request); err != nil {
		httpx.WriteError(w, err)
		return
	}
	id, err := h.access.Authenticate(r.Context(), request.Auth)
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		OK bool   `json:"ok"`
		ID string `json:"id,omitempty"`
	}{OK: id != "", ID: id})
}

// ListRegions returns the canonical region catalog (ТЗ Этап 6).
func (h *RelayHandler) ListRegions(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, region.Catalog)
}

// ListAll handles "GET /servers/all" (admin-only, gated by
// RequireAdminKey in the router): returns every registered relay,
// healthy or not. Used by the Health Monitor to find servers that need
// checking, including ones currently marked unhealthy that may have
// recovered.
func (h *RelayHandler) ListAll(w http.ResponseWriter, r *http.Request) {
	servers, err := h.svc.ListAll(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	dtos := make([]serverDTO, len(servers))
	for i, s := range servers {
		dtos[i] = toServerDTO(s)
	}
	httpx.WriteJSON(w, http.StatusOK, dtos)
}

type registerServerRequest struct {
	ID               string `json:"id"`
	Region           string `json:"region"`
	Host             string `json:"host"`
	Port             int    `json:"port"`
	ConnectionConfig string `json:"connection_config"`
}

func (h *RelayHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerServerRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}

	srv, err := h.svc.Register(r.Context(), relaydomain.ID(req.ID), relaydomain.Region(req.Region), req.Host, req.Port, req.ConnectionConfig, time.Now().UTC())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, toServerDTO(*srv))
}

func (h *RelayHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		httpx.WriteError(w, httpx.ErrMissingPathValue("id"))
		return
	}

	if err := h.svc.Delete(r.Context(), relaydomain.ID(id)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusNoContent, nil)
}

type healthCheckRequest struct {
	ID        string  `json:"id"`
	Healthy   bool    `json:"healthy"`
	LoadRatio float64 `json:"load_ratio"`
	RTTMillis int     `json:"rtt_ms"`
}

func (h *RelayHandler) RecordHealthCheck(w http.ResponseWriter, r *http.Request) {
	var req healthCheckRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}

	err := h.svc.RecordHealthCheck(r.Context(), relaydomain.ID(req.ID), req.Healthy, req.LoadRatio, req.RTTMillis, time.Now().UTC())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusNoContent, nil)
}
