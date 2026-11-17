package consultationshttp_test

import (
	"context"
	"net/http"

	authdomain "learnflow_backend/internal/auth/domain"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	consultationshttp "learnflow_backend/internal/consultations/transport/http"
	appcontext "learnflow_backend/internal/shared/context"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"

	"github.com/justinas/alice"
)

const (
	adminID    = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	slotPath   = "/v1/consultations/slots"
	adminPath  = "/v1/admin/consultations/slots"
	consPath   = "/v1/consultations/consultants"
	validRange = "2026-11-02"
)

type mockService struct {
	getAvailableSlots func(ctx context.Context, slotRange consultationsdomain.SlotRange, consultantID *string) ([]*consultationsdomain.PublicSlot, int, error)
	getAllSlots       func(ctx context.Context, slotRange consultationsdomain.SlotRange, consultantID *string) ([]*consultationsdomain.Slot, int, error)
	updateSlots       func(ctx context.Context, req consultationsdomain.UpdateSlotsRequest) (*consultationsdomain.UpdateSlotsResult, error)
	getConsultants    func(ctx context.Context) ([]*consultationsdomain.Consultant, error)
	createBooking     func(ctx context.Context, req consultationsdomain.CreateBookingRequest) (string, error)
	updateContext     func(ctx context.Context, req consultationsdomain.UpdateBriefContextRequest) error
	addNotes          func(ctx context.Context, req consultationsdomain.AddBriefNotesRequest) error

	rescheduleBooking    func(ctx context.Context, req consultationsdomain.RescheduleBookingRequest) error
	confirmBooking       func(ctx context.Context, id, handledBy string) error
	cancelBookingByUser  func(ctx context.Context, id, userID string) error
	cancelBookingByAdmin func(ctx context.Context, id, adminID string) error
	completeBooking      func(ctx context.Context, id, handledBy string) error
	setNoShowBooking     func(ctx context.Context, id, handledBy string) error
	getUserBookings      func(ctx context.Context, userID string, params pagination.Params) ([]*consultationsdomain.UserBooking, int, error)
	getAdminBookings     func(ctx context.Context, filters consultationsdomain.GetAdminBookingFilters, params pagination.Params) ([]*consultationsdomain.AdminBooking, int, error)
	addNotesToBooking    func(ctx context.Context, req consultationsdomain.AddBookingNotesRequest) error
}

func (m *mockService) GetAvailableSlots(ctx context.Context, slotRange consultationsdomain.SlotRange, consultantID *string) ([]*consultationsdomain.PublicSlot, int, error) {
	if m.getAvailableSlots == nil {
		panic("mockService.GetAvailableSlots not set")
	}

	return m.getAvailableSlots(ctx, slotRange, consultantID)
}

func (m *mockService) GetAllSlots(ctx context.Context, slotRange consultationsdomain.SlotRange, consultantID *string) ([]*consultationsdomain.Slot, int, error) {
	if m.getAllSlots == nil {
		panic("mockService.GetAllSlots not set")
	}

	return m.getAllSlots(ctx, slotRange, consultantID)
}

func (m *mockService) UpdateSlots(ctx context.Context, req consultationsdomain.UpdateSlotsRequest) (*consultationsdomain.UpdateSlotsResult, error) {
	if m.updateSlots == nil {
		panic("mockService.UpdateSlots not set")
	}

	return m.updateSlots(ctx, req)
}

func (m *mockService) GenerateSlots(context.Context) error {
	panic("mockService.GenerateSlots not set")
}

func (m *mockService) GetConsultants(ctx context.Context) ([]*consultationsdomain.Consultant, error) {
	if m.getConsultants == nil {
		panic("mockService.GetConsultants not set")
	}

	return m.getConsultants(ctx)
}

func (m *mockService) CreateBooking(ctx context.Context, req consultationsdomain.CreateBookingRequest) (string, error) {
	if m.createBooking == nil {
		panic("mockService.CreateBooking not set")
	}

	return m.createBooking(ctx, req)
}

func (m *mockService) UpdateContextBrief(ctx context.Context, req consultationsdomain.UpdateBriefContextRequest) error {
	if m.updateContext == nil {
		panic("mockService.UpdateContextBrief not set")
	}

	return m.updateContext(ctx, req)
}

func (m *mockService) AddNotesToBrief(ctx context.Context, req consultationsdomain.AddBriefNotesRequest) error {
	if m.addNotes == nil {
		panic("mockService.AddNotesToBrief not set")
	}

	return m.addNotes(ctx, req)
}

func (m *mockService) RescheduleBooking(ctx context.Context, req consultationsdomain.RescheduleBookingRequest) error {
	if m.rescheduleBooking == nil {
		panic("mockService.RescheduleBooking not set")
	}

	return m.rescheduleBooking(ctx, req)
}

func (m *mockService) ConfirmBooking(ctx context.Context, id, handledBy string) error {
	if m.confirmBooking == nil {
		panic("mockService.ConfirmBooking not set")
	}

	return m.confirmBooking(ctx, id, handledBy)
}

func (m *mockService) CancelBookingByUser(ctx context.Context, id, userID string) error {
	if m.cancelBookingByUser == nil {
		panic("mockService.CancelBookingByUser not set")
	}

	return m.cancelBookingByUser(ctx, id, userID)
}

func (m *mockService) CancelBookingByAdmin(ctx context.Context, id, adminID string) error {
	if m.cancelBookingByAdmin == nil {
		panic("mockService.CancelBookingByAdmin not set")
	}

	return m.cancelBookingByAdmin(ctx, id, adminID)
}

func (m *mockService) CompleteBooking(ctx context.Context, id, handledBy string) error {
	if m.completeBooking == nil {
		panic("mockService.CompleteBooking not set")
	}

	return m.completeBooking(ctx, id, handledBy)
}

func (m *mockService) GetUserBookings(ctx context.Context, userID string, params pagination.Params) ([]*consultationsdomain.UserBooking, int, error) {
	if m.getUserBookings == nil {
		panic("mockService.GetUserBookings not set")
	}

	return m.getUserBookings(ctx, userID, params)
}

func (m *mockService) GetAdminBookings(ctx context.Context, filters consultationsdomain.GetAdminBookingFilters, params pagination.Params) ([]*consultationsdomain.AdminBooking, int, error) {
	if m.getAdminBookings == nil {
		panic("mockService.GetAdminBookings not set")
	}

	return m.getAdminBookings(ctx, filters, params)
}

func (m *mockService) AddNotesToBooking(ctx context.Context, req consultationsdomain.AddBookingNotesRequest) error {
	if m.addNotesToBooking == nil {
		panic("mockService.AddNotesToBooking not set")
	}

	return m.addNotesToBooking(ctx, req)
}

func withAdmin(r *http.Request) *http.Request {
	return r.WithContext(appcontext.WithUser(r.Context(), &authdomain.User{ID: adminID}))
}

func newHTTPFixture(svc *mockService, method, path string) *testutil.HTTPFixture {
	mux := http.NewServeMux()
	consultationshttp.NewHTTPHandler(svc, testutil.NewTestLogger()).RegisterRoutes(mux, alice.Chain{}, alice.Chain{}, alice.Chain{})

	return testutil.NewHTTPFixture(mux, method, path)
}

func (m *mockService) SetNoShowBooking(ctx context.Context, id, handledBy string) error {
	if m.setNoShowBooking == nil {
		panic("mockService.SetNoShowBooking not set")
	}

	return m.setNoShowBooking(ctx, id, handledBy)
}
