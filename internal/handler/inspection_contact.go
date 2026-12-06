package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/appraisal-crm/request-service/internal/middleware"
	"github.com/appraisal-crm/request-service/internal/service"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type inspectionContactResponse struct {
	Address     *string `json:"address"`
	PhoneNumber string  `json:"phone_number"`
}

// inspectionContact godoc
// @Summary Get the address and phone for an assigned inspection
// @Description Available to the assigned inspector. The address can be null on older or incomplete requests.
// @Tags inspections
// @Produce json
// @Security BearerAuth
// @Param id path string true "Inspection ID"
// @Success 200 {object} inspectionContactResponse
// @Failure 400 {object} errorResponse
// @Failure 401 {object} errorResponse
// @Failure 403 {object} errorResponse
// @Failure 404 {object} errorResponse
// @Failure 500 {object} errorResponse
// @Failure 502 {object} errorResponse
// @Router /inspections/{id}/contact [get]
func (h *requestHandler) inspectionContact(inspectServiceURL string) http.HandlerFunc {
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	baseURL := strings.TrimRight(inspectServiceURL, "/")

	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			respondError(w, http.StatusBadRequest, "invalid inspection id")
			return
		}
		userID, ok := middleware.UserIDFromContext(r.Context())
		if !ok {
			respondError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		// inspect-service owns the current assignment. Read it under the caller's identity.
		lookup, err := http.NewRequestWithContext(r.Context(), http.MethodGet, baseURL+"/inspections/"+id.String(), nil)
		if err != nil {
			respondError(w, http.StatusBadGateway, "failed to verify inspection assignment")
			return
		}
		lookup.Header.Set("Authorization", r.Header.Get("Authorization"))
		res, err := client.Do(lookup)
		if err != nil {
			respondError(w, http.StatusBadGateway, "failed to verify inspection assignment")
			return
		}
		defer res.Body.Close()
		if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusForbidden {
			respondError(w, http.StatusNotFound, "inspection contact not found")
			return
		}
		var inspection struct {
			ID          uuid.UUID `json:"id"`
			RequestID   uuid.UUID `json:"request_id"`
			InspectorID uuid.UUID `json:"inspector_id"`
		}
		if res.StatusCode != http.StatusOK ||
			json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&inspection) != nil ||
			inspection.ID != id || inspection.RequestID == uuid.Nil {
			respondError(w, http.StatusBadGateway, "failed to verify inspection assignment")
			return
		}
		if inspection.InspectorID != userID {
			respondError(w, http.StatusNotFound, "inspection contact not found")
			return
		}

		req, err := h.svc.GetByID(r.Context(), inspection.RequestID)
		if err != nil {
			if errors.Is(err, service.ErrNotFound) {
				respondError(w, http.StatusNotFound, "inspection contact not found")
				return
			}
			respondError(w, http.StatusInternalServerError, "failed to get inspection contact")
			return
		}
		respondJSON(w, http.StatusOK, inspectionContactResponse{Address: req.Address, PhoneNumber: req.PhoneNumber})
	}
}
