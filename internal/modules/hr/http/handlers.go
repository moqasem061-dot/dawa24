package http

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/hr"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/httpx"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// Handler exposes HR HTTP endpoints.
type Handler struct {
	service *hr.Service
	log     *slog.Logger
}

// NewHandler creates an HR HTTP handler.
func NewHandler(service *hr.Service, log *slog.Logger) *Handler {
	return &Handler{service: service, log: log}
}

// RegisterRoutes registers HR routes on a Chi router.
//
// Creating an employee record and writing working hours are team-management
// actions, gated on the same keys the team screens use rather than on mere
// membership of an approved organisation.
func (h *Handler) RegisterRoutes(r chi.Router) {
	// Reads are gated too (audit M10): being a member of the organisation is
	// not enough to list colleagues. Salary is further limited to HR managers.
	r.Group(func(g chi.Router) {
		g.Use(authctx.RequirePermission(
			"vendor.team.view", "pharmacy.team.view", "hr.job.manage", "hr.admin"))
		g.Get("/api/v1/hr/employees/{id}", h.GetEmployee)
		g.Get("/api/v1/hr/employees", h.ListEmployees)
		g.Get("/api/v1/hr/work-times", h.ListWorkTimes)
	})

	r.Group(func(g chi.Router) {
		g.Use(authctx.RequirePermission(
			"vendor.team.create", "pharmacy.team.create", "hr.job.manage", "hr.admin"))
		g.Post("/api/v1/hr/employees", h.CreateEmployee)
	})
	r.Group(func(g chi.Router) {
		g.Use(authctx.RequirePermission(
			"vendor.team.update", "pharmacy.team.update", "hr.job.manage", "hr.admin"))
		g.Post("/api/v1/hr/work-times", h.SaveWorkTimes)
	})

	h.RegisterAdminRoutes(r)
}

// CreateEmployee handles onboarding a staff member.
func (h *Handler) CreateEmployee(w http.ResponseWriter, r *http.Request) {
	var e hr.Employee
	if err := httpx.DecodeJSON(w, r, &e); err != nil {
		httpx.Error(w, r, h.log, err)
		return
	}

	created, err := h.service.CreateEmployee(r.Context(), &e)
	if err != nil {
		httpx.Error(w, r, h.log, err)
		return
	}

	httpx.JSON(w, http.StatusCreated, created)
}

// GetEmployee retrieves an employee profile.
func (h *Handler) GetEmployee(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		httpx.Error(w, r, h.log, apperr.Validation("id.invalid", "Invalid employee ID", nil))
		return
	}

	emp, err := h.service.GetEmployee(r.Context(), id)
	if err != nil {
		httpx.Error(w, r, h.log, err)
		return
	}

	httpx.JSON(w, http.StatusOK, maskSalary(r, emp))
}

// canSeeSalary reports whether the caller manages the team or HR. Viewing the
// team is not enough to see what colleagues are paid.
func canSeeSalary(r *http.Request) bool {
	actor, ok := authctx.From(r.Context())
	return ok && actor.CanAny("vendor.team.update", "pharmacy.team.update", "hr.job.manage", "hr.admin")
}

// maskSalary returns the employee with pay hidden unless the caller may see it.
// It works on a copy, so a cached or shared record is never altered.
func maskSalary(r *http.Request, e *hr.Employee) *hr.Employee {
	if e == nil || canSeeSalary(r) {
		return e
	}
	cp := *e
	cp.BaseSalary, cp.VariableSalary = money.Zero, money.Zero
	return &cp
}

// ListEmployees returns employees.
func (h *Handler) ListEmployees(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	employees, err := h.service.ListEmployees(r.Context(), limit, offset)
	if err != nil {
		httpx.Error(w, r, h.log, err)
		return
	}

	for i, e := range employees {
		employees[i] = maskSalary(r, e)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"employees": employees})
}

// SaveWorkTimes updates operating hours.
func (h *Handler) SaveWorkTimes(w http.ResponseWriter, r *http.Request) {
	var times []*hr.WorkTime
	if err := httpx.DecodeJSON(w, r, &times); err != nil {
		httpx.Error(w, r, h.log, err)
		return
	}

	if err := h.service.SaveWorkTimes(r.Context(), times); err != nil {
		httpx.Error(w, r, h.log, err)
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]string{"status": "saved"})
}

// ListWorkTimes returns operating hours.
func (h *Handler) ListWorkTimes(w http.ResponseWriter, r *http.Request) {
	times, err := h.service.ListWorkTimes(r.Context())
	if err != nil {
		httpx.Error(w, r, h.log, err)
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{"work_times": times})
}
