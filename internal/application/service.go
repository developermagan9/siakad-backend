package application

import (
	"time"

	academictermsvc "github.com/example/siakad-backend/internal/service/academicterm"
	auditsvc "github.com/example/siakad-backend/internal/service/audit"
	authsvc "github.com/example/siakad-backend/internal/service/auth"
	facultysvc "github.com/example/siakad-backend/internal/service/faculty"
	lecturersvc "github.com/example/siakad-backend/internal/service/lecturer"
	rolesvc "github.com/example/siakad-backend/internal/service/role"
	roomsvc "github.com/example/siakad-backend/internal/service/room"
	studentsvc "github.com/example/siakad-backend/internal/service/student"
	usersvc "github.com/example/siakad-backend/internal/service/user"
	"github.com/example/siakad-backend/pkg/config"
	"github.com/example/siakad-backend/pkg/jwtauth"
	"github.com/example/siakad-backend/pkg/logger"
	"github.com/example/siakad-backend/pkg/mailer"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/ratelimit"
)

// AppServiceList holds all domain services wired in the composition root,
// matching his-backend/internal/application/service.go.
type AppServiceList struct {
	log         *logger.Logger
	AuditSvc    *auditsvc.Service
	AuthSvc     *authsvc.Service
	UserSvc     *usersvc.Service
	RoleSvc     *rolesvc.Service
	FacultySvc  *facultysvc.Service
	LecturerSvc *lecturersvc.Service
	RoomSvc     *roomsvc.Service
	TermSvc     *academictermsvc.Service
	StudentSvc  *studentsvc.Service
}

// ServiceInfra are infrastructure collaborators shared by services.
type ServiceInfra struct {
	TokenAuth *jwtauth.JWTAuth
	Limiter   ratelimit.Counter
	Mailer    mailer.Mailer
	// Now overrides the clock (integration tests). Nil means time.Now in UTC.
	Now func() time.Time
}

// NewAppServiceList initializes the service container.
func NewAppServiceList(log *logger.Logger) *AppServiceList {
	return &AppServiceList{log: log}
}

// BuildAllServices constructs all domain services and wires cross-service dependencies.
func (s *AppServiceList) BuildAllServices(cfg *config.Config, storageDB *mysqldb.Storage, infra ServiceInfra) {
	s.AuditSvc = auditsvc.NewService(storageDB)
	s.AuthSvc = authsvc.NewService(authsvc.Config{
		AccessTTL:         time.Duration(cfg.JwtAuth.ExpiredInSec) * time.Second,
		RefreshTTL:        time.Duration(cfg.JwtAuth.RefreshExpiredInSec) * time.Second,
		SessionMaxAge:     cfg.Auth.SessionMaxAge,
		RefreshReuseGrace: cfg.Auth.RefreshReuseGrace,
		MaxFailedLogins:   cfg.Auth.MaxFailedLogins,
		LockoutDuration:   cfg.Auth.LockoutDuration,
		PasswordResetTTL:  cfg.Auth.PasswordResetTTL,
		ActivationTTL:     cfg.Auth.ActivationTTL,
		FrontendBaseURL:   cfg.Auth.FrontendBaseURL,
	}, storageDB, authsvc.Deps{
		Log:       s.log,
		TokenAuth: infra.TokenAuth,
		Limiter:   infra.Limiter,
		Mailer:    infra.Mailer,
		Audit:     s.AuditSvc,
		Now:       infra.Now,
	})
	s.UserSvc = usersvc.NewService(storageDB, s.AuthSvc, s.AuditSvc, infra.Now)
	s.RoleSvc = rolesvc.NewService(storageDB, s.AuditSvc)
	s.FacultySvc = facultysvc.NewService(storageDB, s.AuditSvc)
	s.LecturerSvc = lecturersvc.NewService(storageDB, s.UserSvc, s.AuthSvc, s.AuditSvc)
	s.RoomSvc = roomsvc.NewService(storageDB, s.AuditSvc)
	s.TermSvc = academictermsvc.NewService(storageDB, s.AuditSvc, infra.Now)
	s.StudentSvc = studentsvc.NewService(storageDB, s.UserSvc, s.AuthSvc, s.AuditSvc, infra.Now)
}
