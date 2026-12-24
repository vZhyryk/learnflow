package adminservice

import (
	admindomain "learnflow_backend/internal/admin/domain"
	auditdomain "learnflow_backend/internal/audit/domain"
	"learnflow_backend/internal/events"
)

// Service implements admindomain.Service.
type Service struct {
	announRepo      admindomain.AnnouncementRepository
	userRepo        admindomain.UserRepository
	actionRepo      admindomain.AdminActionRepository
	sessionRepo     admindomain.SessionRepository
	courseRepo      admindomain.CourseRepository
	contentItemRepo admindomain.ContentItemRepository
	transactor      admindomain.Transactor
	outbox          *events.OutboxWriter
	blocklist       admindomain.UserBlockList
	bookings        admindomain.BookingCanceller
	progress        admindomain.CourseProgressSyncer
	operations      map[admindomain.UserAdminOperation]userOperation
}

// Repos groups the repositories the admin Service depends on.
type Repos struct {
	AnnounRepo      admindomain.AnnouncementRepository
	UserRepo        admindomain.UserRepository
	ActionRepo      admindomain.AdminActionRepository
	SessionRepo     admindomain.SessionRepository
	CourseRepo      admindomain.CourseRepository
	ContentItemRepo admindomain.ContentItemRepository
}

// Utils groups the non-repository dependencies of the admin Service.
type Utils struct {
	Transactor admindomain.Transactor
	Outbox     *events.OutboxWriter
	Blocklist  admindomain.UserBlockList
	Bookings   admindomain.BookingCanceller
	Progress   admindomain.CourseProgressSyncer
}

var _ admindomain.Service = (*Service)(nil)

// New returns a new Service wired to its repositories, transactor, outbox and blocklist.
func New(
	repos Repos,
	utils Utils,
) *Service {
	s := &Service{
		announRepo:      repos.AnnounRepo,
		userRepo:        repos.UserRepo,
		actionRepo:      repos.ActionRepo,
		sessionRepo:     repos.SessionRepo,
		courseRepo:      repos.CourseRepo,
		contentItemRepo: repos.ContentItemRepo,
		transactor:      utils.Transactor,
		outbox:          utils.Outbox,
		blocklist:       utils.Blocklist,
		bookings:        utils.Bookings,
		progress:        utils.Progress,
	}
	s.operations = map[admindomain.UserAdminOperation]userOperation{
		admindomain.RevokeUserRole: {s.userRepo.RevokeUserRole, auditdomain.ActionRevokeSubadmin},
		admindomain.AssignUserRole: {s.userRepo.AssignUserRole, auditdomain.ActionAssignSubadmin},
		admindomain.DeleteUser:     {s.userRepo.DeleteUser, auditdomain.ActionDeleteUser},
		admindomain.RestoreUser:    {s.userRepo.RestoreUser, auditdomain.ActionRestoreUser},
		admindomain.BlockUser:      {s.userRepo.BlockUser, auditdomain.ActionBlockUser},
		admindomain.UnBlockUser:    {s.userRepo.UnBlockUser, auditdomain.ActionUnblockUser},
	}

	return s
}
