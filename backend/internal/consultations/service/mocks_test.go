package consultationsservice

import (
	"context"
	"encoding/json"
	"time"

	auditdomain "learnflow_backend/internal/audit/domain"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/pagination"
	"learnflow_backend/internal/shared/testutil"
)

type mockSlotRepo struct {
	getAvailableSlots      func(ctx context.Context, from, to, notBefore time.Time, consultantID *string) ([]*consultationsdomain.PublicSlot, int, error)
	getAllSlots            func(ctx context.Context, from, to time.Time, consultantID *string) ([]*consultationsdomain.Slot, int, error)
	updateSlotsStatus      func(ctx context.Context, ids []string, status consultationsdomain.SlotStatus, updatedBy string) error
	getSlotsByIDsForUpdate func(ctx context.Context, ids []string) ([]*consultationsdomain.Slot, error)
	createSlotsIfMissing   func(ctx context.Context, consultantID string, dates []time.Time, starts []string, durationMinutes int) error
	getConsultants         func(ctx context.Context) ([]*consultationsdomain.User, error)
	getSlotByID            func(ctx context.Context, id string) (*consultationsdomain.Slot, error)
	scheduleBookSlot       func(ctx context.Context, id, updatedBy string) error
	freeSlot               func(ctx context.Context, id, updatedBy string) (*consultationsdomain.Slot, error)
	getUserByID            func(ctx context.Context, id string) (*consultationsdomain.User, error)
}

func (m *mockSlotRepo) GetAvailableSlots(ctx context.Context, from, to, notBefore time.Time, consultantID *string) ([]*consultationsdomain.PublicSlot, int, error) {
	if m.getAvailableSlots == nil {
		panic("mockSlotRepo.GetAvailableSlots: not set")
	}

	return m.getAvailableSlots(ctx, from, to, notBefore, consultantID)
}

func (m *mockSlotRepo) GetAllSlots(ctx context.Context, from, to time.Time, consultantID *string) ([]*consultationsdomain.Slot, int, error) {
	if m.getAllSlots == nil {
		panic("mockSlotRepo.GetAllSlots: not set")
	}

	return m.getAllSlots(ctx, from, to, consultantID)
}

func (m *mockSlotRepo) UpdateSlotsStatus(ctx context.Context, ids []string, status consultationsdomain.SlotStatus, updatedBy string) error {
	if m.updateSlotsStatus == nil {
		panic("mockSlotRepo.UpdateSlotsStatus: not set")
	}

	return m.updateSlotsStatus(ctx, ids, status, updatedBy)
}

func (m *mockSlotRepo) GetSlotsByIDsForUpdate(ctx context.Context, ids []string) ([]*consultationsdomain.Slot, error) {
	if m.getSlotsByIDsForUpdate == nil {
		return nil, nil // unset: a reschedule only locks with it, the rows are not used
	}

	return m.getSlotsByIDsForUpdate(ctx, ids)
}

func (m *mockSlotRepo) CreateSlotsIfMissing(ctx context.Context, consultantID string, dates []time.Time, starts []string, durationMinutes int) error {
	if m.createSlotsIfMissing == nil {
		panic("mockSlotRepo.CreateSlotsIfMissing: not set")
	}

	return m.createSlotsIfMissing(ctx, consultantID, dates, starts, durationMinutes)
}

func (m *mockSlotRepo) GetConsultants(ctx context.Context) ([]*consultationsdomain.User, error) {
	if m.getConsultants == nil {
		panic("mockSlotRepo.GetConsultants: not set")
	}

	return m.getConsultants(ctx)
}

func (m *mockSlotRepo) GetSlotByID(ctx context.Context, id string) (*consultationsdomain.Slot, error) {
	if m.getSlotByID == nil {
		panic("mockSlotRepo.GetSlotByID: not set")
	}

	return m.getSlotByID(ctx, id)
}

func (m *mockSlotRepo) ScheduleBookSlot(ctx context.Context, id, updatedBy string) error {
	if m.scheduleBookSlot == nil {
		panic("mockSlotRepo.ScheduleBookSlot: not set")
	}

	return m.scheduleBookSlot(ctx, id, updatedBy)
}

func (m *mockSlotRepo) FreeSlot(ctx context.Context, id, updatedBy string) (*consultationsdomain.Slot, error) {
	if m.freeSlot == nil {
		panic("mockSlotRepo.FreeSlot: not set")
	}

	return m.freeSlot(ctx, id, updatedBy)
}

func (m *mockSlotRepo) GetUserByID(ctx context.Context, id string) (*consultationsdomain.User, error) {
	if m.getUserByID == nil {
		panic("mockSlotRepo.GetUserByID: not set")
	}

	return m.getUserByID(ctx, id)
}

type mockActionRepo struct {
	createAdminAction func(ctx context.Context, action *auditdomain.AdminAction) error
}

func (m *mockActionRepo) CreateAdminAction(ctx context.Context, action *auditdomain.AdminAction) error {
	if m.createAdminAction == nil {
		panic("mockActionRepo.CreateAdminAction: not set")
	}

	return m.createAdminAction(ctx, action)
}

type activityCall struct {
	userID       *string
	eventType    string
	resourceType string
	resourceID   string
	metadata     json.RawMessage
}

// mockActivity records every InsertLog call; err, when set, makes each call fail.
type mockActivity struct {
	calls []activityCall
	err   error
}

func (m *mockActivity) InsertLog(_ context.Context, userID *string, eventType, resourceType, resourceID string, metadata json.RawMessage) error {
	m.calls = append(m.calls, activityCall{userID, eventType, resourceType, resourceID, metadata})

	return m.err
}

type mockBriefRepo struct {
	createBrief        func(ctx context.Context, brief *consultationsdomain.Brief) (*consultationsdomain.Brief, error)
	updateContextBrief func(ctx context.Context, brief consultationsdomain.Brief) error
	addNotesToBrief    func(ctx context.Context, notes, id, adminID string) error
	updateSlotBrief    func(ctx context.Context, briefID, userID, slotID string) error
	getBriefByID       func(ctx context.Context, briefID string) (*consultationsdomain.Brief, error)
}

func (m *mockBriefRepo) CreateBrief(ctx context.Context, brief *consultationsdomain.Brief) (*consultationsdomain.Brief, error) {
	if m.createBrief == nil {
		panic("mockBriefRepo.CreateBrief: not set")
	}

	return m.createBrief(ctx, brief)
}

func (m *mockBriefRepo) UpdateContextBrief(ctx context.Context, brief consultationsdomain.Brief) error {
	if m.updateContextBrief == nil {
		panic("mockBriefRepo.UpdateContextBrief: not set")
	}

	return m.updateContextBrief(ctx, brief)
}

func (m *mockBriefRepo) AddNotesToBrief(ctx context.Context, notes, id, adminID string) error {
	if m.addNotesToBrief == nil {
		panic("mockBriefRepo.AddNotesToBrief: not set")
	}

	return m.addNotesToBrief(ctx, notes, id, adminID)
}

func (m *mockBriefRepo) UpdateSlotBrief(ctx context.Context, briefID, userID, slotID string) error {
	if m.updateSlotBrief == nil {
		panic("mockBriefRepo.UpdateSlotBrief: not set")
	}

	return m.updateSlotBrief(ctx, briefID, userID, slotID)
}

func (m *mockBriefRepo) GetBriefByID(ctx context.Context, briefID string) (*consultationsdomain.Brief, error) {
	if m.getBriefByID == nil {
		panic("mockBriefRepo.GetBriefByID: not set")
	}

	return m.getBriefByID(ctx, briefID)
}

type mockBookingRepo struct {
	cancelBooking             func(ctx context.Context, id string) error
	getUpcomingBookingsOfUser func(ctx context.Context, userID string) ([]*consultationsdomain.Booking, error)
	getUnconfirmedBookings    func(ctx context.Context, olderThan time.Time) ([]*consultationsdomain.Booking, error)
	lockAndCountUpcoming      func(ctx context.Context, userID string) (int, error)
	createBooking             func(ctx context.Context, booking *consultationsdomain.Booking) (*consultationsdomain.Booking, error)
	updateBookingSlot         func(ctx context.Context, id, slotID string, scheduledAt time.Time) error
	confirmBooking            func(ctx context.Context, id, handledBy string) error
	cancelBookingByUser       func(ctx context.Context, id, userID string) error
	cancelBookingByAdmin      func(ctx context.Context, id, adminID string) error
	completeBooking           func(ctx context.Context, id, handledBy string) error
	setNoShowBooking          func(ctx context.Context, id, handledBy string) error
	getUserBookings           func(ctx context.Context, userID string, params pagination.Params) ([]*consultationsdomain.UserBooking, int, error)
	getAdminBookings          func(ctx context.Context, filters consultationsdomain.GetAdminBookingFilters, params pagination.Params) ([]*consultationsdomain.AdminBooking, int, error)
	addNotesToBooking         func(ctx context.Context, notes, id string) error
	getBookingByIDByUser      func(ctx context.Context, id, userID string) (*consultationsdomain.Booking, error)
	getBookingByIDByAdmin     func(ctx context.Context, id, adminID string) (*consultationsdomain.Booking, error)
	getBookingByBriefID       func(ctx context.Context, briefID string) (*consultationsdomain.Booking, error)
	replaceReminders          func(ctx context.Context, bookingID, clientID, consultantID string, plans []consultationsdomain.ReminderPlan) error
	cancelReminders           func(ctx context.Context, bookingID string) error
}

func (m *mockBookingRepo) CreateBooking(ctx context.Context, booking *consultationsdomain.Booking) (*consultationsdomain.Booking, error) {
	if m.createBooking == nil {
		panic("mockBookingRepo.CreateBooking: not set")
	}

	return m.createBooking(ctx, booking)
}

func (m *mockBookingRepo) LockAndCountUpcomingBookings(ctx context.Context, userID string) (int, error) {
	if m.lockAndCountUpcoming == nil {
		panic("mockBookingRepo.LockAndCountUpcomingBookings: not set")
	}

	return m.lockAndCountUpcoming(ctx, userID)
}

func (m *mockBookingRepo) UpdateBookingSlot(ctx context.Context, id, slotID string, scheduledAt time.Time) error {
	if m.updateBookingSlot == nil {
		panic("mockBookingRepo.UpdateBookingSlot: not set")
	}

	return m.updateBookingSlot(ctx, id, slotID, scheduledAt)
}

func (m *mockBookingRepo) ConfirmBooking(ctx context.Context, id, handledBy string) error {
	if m.confirmBooking == nil {
		panic("mockBookingRepo.ConfirmBooking: not set")
	}

	return m.confirmBooking(ctx, id, handledBy)
}

func (m *mockBookingRepo) CancelBookingByUser(ctx context.Context, id, userID string) error {
	if m.cancelBookingByUser == nil {
		panic("mockBookingRepo.CancelBookingByUser: not set")
	}

	return m.cancelBookingByUser(ctx, id, userID)
}

func (m *mockBookingRepo) CancelBookingByAdmin(ctx context.Context, id, adminID string) error {
	if m.cancelBookingByAdmin == nil {
		panic("mockBookingRepo.CancelBookingByAdmin: not set")
	}

	return m.cancelBookingByAdmin(ctx, id, adminID)
}

func (m *mockBookingRepo) CompleteBooking(ctx context.Context, id, handledBy string) error {
	if m.completeBooking == nil {
		panic("mockBookingRepo.CompleteBooking: not set")
	}

	return m.completeBooking(ctx, id, handledBy)
}

func (m *mockBookingRepo) GetUserBookings(ctx context.Context, userID string, params pagination.Params) ([]*consultationsdomain.UserBooking, int, error) {
	if m.getUserBookings == nil {
		panic("mockBookingRepo.GetUserBookings: not set")
	}

	return m.getUserBookings(ctx, userID, params)
}

func (m *mockBookingRepo) GetAdminBookings(ctx context.Context, filters consultationsdomain.GetAdminBookingFilters, params pagination.Params) ([]*consultationsdomain.AdminBooking, int, error) {
	if m.getAdminBookings == nil {
		panic("mockBookingRepo.GetAdminBookings: not set")
	}

	return m.getAdminBookings(ctx, filters, params)
}

func (m *mockBookingRepo) AddNotesToBooking(ctx context.Context, notes, id string) error {
	if m.addNotesToBooking == nil {
		panic("mockBookingRepo.AddNotesToBooking: not set")
	}

	return m.addNotesToBooking(ctx, notes, id)
}

func (m *mockBookingRepo) GetBookingByIDByUser(ctx context.Context, id, userID string) (*consultationsdomain.Booking, error) {
	if m.getBookingByIDByUser == nil {
		panic("mockBookingRepo.GetBookingByIDByUser: not set")
	}

	return m.getBookingByIDByUser(ctx, id, userID)
}

func (m *mockBookingRepo) GetBookingByIDByAdmin(ctx context.Context, id, adminID string) (*consultationsdomain.Booking, error) {
	if m.getBookingByIDByAdmin == nil {
		panic("mockBookingRepo.GetBookingByIDByAdmin: not set")
	}

	return m.getBookingByIDByAdmin(ctx, id, adminID)
}

func newTestService(slotRepo *mockSlotRepo, actionRepo *mockActionRepo) *Service {
	return newTestServiceWithBriefs(slotRepo, &mockBriefRepo{}, actionRepo)
}

func newTestServiceWithBriefs(slotRepo *mockSlotRepo, briefRepo *mockBriefRepo, actionRepo *mockActionRepo) *Service {
	return newTestBookingService(slotRepo, briefRepo, &mockBookingRepo{}, actionRepo)
}

func newTestBookingService(slotRepo *mockSlotRepo, briefRepo *mockBriefRepo, bookingRepo *mockBookingRepo, actionRepo *mockActionRepo) *Service {
	return newTestBookingServiceWithOutbox(testRepos{slot: slotRepo, brief: briefRepo, booking: bookingRepo, action: actionRepo}, testutil.NewNoopOutbox())
}

type testRepos struct {
	slot     *mockSlotRepo
	brief    *mockBriefRepo
	booking  *mockBookingRepo
	action   *mockActionRepo
	activity *mockActivity
}

func newTestBookingServiceWithOutbox(repos testRepos, outbox *events.OutboxWriter) *Service {
	slotRepo, briefRepo, bookingRepo, actionRepo, activity := repos.slot, repos.brief, repos.booking, repos.action, repos.activity
	if slotRepo == nil {
		slotRepo = &mockSlotRepo{}
	}
	if briefRepo == nil {
		briefRepo = &mockBriefRepo{}
	}
	if bookingRepo == nil {
		bookingRepo = &mockBookingRepo{}
	}
	if bookingRepo.replaceReminders == nil {
		bookingRepo.replaceReminders = func(context.Context, string, string, string, []consultationsdomain.ReminderPlan) error { return nil }
	}
	if bookingRepo.cancelReminders == nil {
		bookingRepo.cancelReminders = func(context.Context, string) error { return nil }
	}
	if actionRepo == nil {
		actionRepo = &mockActionRepo{}
	}
	if activity == nil {
		activity = &mockActivity{}
	}

	return New(Repos{SlotRepo: slotRepo, BriefRepo: briefRepo, BookingRepo: bookingRepo, ActionRepo: actionRepo, ActivityLog: activity}, testutil.NoopTransactor{}, testSchedule(), outbox)
}

func testSchedule() consultationsdomain.SlotSchedule {
	loc, err := time.LoadLocation(consultationsdomain.SlotTimeZone)
	if err != nil {
		panic(err)
	}

	return consultationsdomain.DefaultSlotSchedule(loc)
}

func (m *mockBookingRepo) GetBookingByBriefID(ctx context.Context, briefID string) (*consultationsdomain.Booking, error) {
	if m.getBookingByBriefID == nil {
		panic("mockBookingRepo.GetBookingByBriefID: not set")
	}

	return m.getBookingByBriefID(ctx, briefID)
}

func (m *mockBookingRepo) SetNoShowBooking(ctx context.Context, id, handledBy string) error {
	if m.setNoShowBooking == nil {
		panic("mockBookingRepo.SetNoShowBooking: not set")
	}

	return m.setNoShowBooking(ctx, id, handledBy)
}

func (m *mockBookingRepo) ReplaceReminders(ctx context.Context, bookingID, clientID, consultantID string, plans []consultationsdomain.ReminderPlan) error {
	if m.replaceReminders == nil {
		panic("mockBookingRepo.ReplaceReminders: not set")
	}

	return m.replaceReminders(ctx, bookingID, clientID, consultantID, plans)
}

func (m *mockBookingRepo) CancelBooking(ctx context.Context, id string) error {
	if m.cancelBooking == nil {
		panic("mockBookingRepo.CancelBooking: not set")
	}

	return m.cancelBooking(ctx, id)
}

func (m *mockBookingRepo) GetUpcomingBookingsOfUser(ctx context.Context, userID string) ([]*consultationsdomain.Booking, error) {
	if m.getUpcomingBookingsOfUser == nil {
		panic("mockBookingRepo.GetUpcomingBookingsOfUser: not set")
	}

	return m.getUpcomingBookingsOfUser(ctx, userID)
}

func (m *mockBookingRepo) GetUnconfirmedBookings(ctx context.Context, olderThan time.Time) ([]*consultationsdomain.Booking, error) {
	if m.getUnconfirmedBookings == nil {
		panic("mockBookingRepo.GetUnconfirmedBookings: not set")
	}

	return m.getUnconfirmedBookings(ctx, olderThan)
}

func (m *mockBookingRepo) CancelReminders(ctx context.Context, bookingID string) error {
	if m.cancelReminders == nil {
		panic("mockBookingRepo.CancelReminders: not set")
	}

	return m.cancelReminders(ctx, bookingID)
}
