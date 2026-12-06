package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/appraisal-crm/request-service/internal/domain"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func TestInspectionContact(t *testing.T) {
	inspectionID, inspectorID, requestID := uuid.New(), uuid.New(), uuid.New()
	address := "Test address"
	request := domain.Request{
		ID: requestID, Address: &address, PhoneNumber: "+79001234567", Email: "other-data@example.test",
	}

	for _, tt := range []struct {
		name           string
		upstreamStatus int
		assignee       uuid.UUID
		wantStatus     int
	}{
		{"assigned inspector", http.StatusOK, inspectorID, http.StatusOK},
		{"another inspector even with broader roles", http.StatusOK, uuid.New(), http.StatusNotFound},
		{"unassigned inspection", http.StatusOK, uuid.Nil, http.StatusNotFound},
		{"upstream denies access", http.StatusForbidden, uuid.Nil, http.StatusNotFound},
		{"upstream unavailable", http.StatusServiceUnavailable, uuid.Nil, http.StatusBadGateway},
	} {
		t.Run(tt.name, func(t *testing.T) {
			inspect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodGet, r.Method)
				assert.Equal(t, "/inspections/"+inspectionID.String(), r.URL.Path)
				assert.Equal(t, "Bearer inspector-token", r.Header.Get("Authorization"))
				w.WriteHeader(tt.upstreamStatus)
				if tt.upstreamStatus == http.StatusOK {
					assert.NoError(t, json.NewEncoder(w).Encode(map[string]uuid.UUID{
						"id": inspectionID, "request_id": requestID, "inspector_id": tt.assignee,
					}))
				}
			}))
			defer inspect.Close()

			svc := &mockService{}
			if tt.wantStatus == http.StatusOK {
				svc.On("GetByID", mock.Anything, requestID).Return(&request, nil).Once()
			}
			r := newAuthedRequest(http.MethodGet, "/inspections/"+inspectionID.String()+"/contact", "", reqOptions{
				userID: inspectorID, roles: []string{"inspector", "appraiser"},
				urlParams: map[string]string{"id": inspectionID.String()},
			})
			r.Header.Set("Authorization", "Bearer inspector-token")
			w := httptest.NewRecorder()
			newRequestHandler(svc).inspectionContact(inspect.URL).ServeHTTP(w, r)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
			if tt.wantStatus == http.StatusOK {
				assert.JSONEq(t, `{"address":"Test address","phone_number":"+79001234567"}`, w.Body.String())
			} else {
				svc.AssertNotCalled(t, "GetByID", mock.Anything, mock.Anything)
			}
			svc.AssertExpectations(t)
		})
	}
}
