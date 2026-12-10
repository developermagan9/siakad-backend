package restrouter

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/example/siakad-backend/docs"
	"github.com/example/siakad-backend/internal/application"
	"github.com/example/siakad-backend/internal/httpx"
	"github.com/example/siakad-backend/internal/middleware"
	authhandler "github.com/example/siakad-backend/internal/router/restapi/auth"
	facultieshandler "github.com/example/siakad-backend/internal/router/restapi/faculties"
	lecturershandler "github.com/example/siakad-backend/internal/router/restapi/lecturers"
	mehandler "github.com/example/siakad-backend/internal/router/restapi/me"
	roleshandler "github.com/example/siakad-backend/internal/router/restapi/roles"
	roomshandler "github.com/example/siakad-backend/internal/router/restapi/rooms"
	studentshandler "github.com/example/siakad-backend/internal/router/restapi/students"
	usershandler "github.com/example/siakad-backend/internal/router/restapi/users"
	"github.com/example/siakad-backend/internal/router/servicestatus"
	lecturersvc "github.com/example/siakad-backend/internal/service/lecturer"
	roomsvc "github.com/example/siakad-backend/internal/service/room"
	studentsvc "github.com/example/siakad-backend/internal/service/student"
	usersvc "github.com/example/siakad-backend/internal/service/user"
)

// buildVersionOne registers /api/v1. Access rules at a glance:
//
//	/auth/*                         public (login, refresh, logout, forgot/reset password)
//	GET /me, POST /me/password      any signed-in user, even with a temporary password
//	everything else                 signed in AND temporary password already replaced
//	/users, /roles, /permissions    plus the permission checked on each route (user:*, role:*)
//	/faculties, /study-programs, /lecturers, /students   (faculty:*, lecturer:*, student:*)
//	/rooms                          ruang kuliah (room:*)
//	GET /me/student                 self-service biodata (student:read_own)
func buildVersionOne(deps *application.Dependencies) http.Handler {
	r := chi.NewRouter()
	svcs := deps.AppServiceList

	r.Get("/swagger", docs.ServeSwaggerUI)
	r.Mount("/service-status", servicestatus.Handler(deps.AppInfo))

	r.Route("/auth", authhandler.Routes(svcs.AuthSvc, deps.TokenAuth, deps.Cfg.IsProduction()))

	me := mehandler.NewHandler(svcs.AuthSvc)
	r.Group(func(r chi.Router) {
		r.Use(middleware.Authenticate(deps.TokenAuth, svcs.AuthSvc))

		r.Get("/me", me.Get)
		r.Post("/me/password", me.ChangePassword)

		r.Group(func(r chi.Router) {
			r.Use(middleware.RequirePasswordChanged)

			r.Get("/me/sessions", me.Sessions)
			r.Post("/me/sessions/revoke-others", me.RevokeOtherSessions)
			r.Delete("/me/sessions/{sessionId}", me.RevokeSession)

			r.Method(http.MethodGet, "/me/student", studentshandler.MineHandler(svcs.StudentSvc))

			r.Route("/users", usershandler.Routes(svcs.UserSvc, usersvc.SortColumns()))
			r.Route("/roles", roleshandler.Routes(svcs.RoleSvc))
			r.Method(http.MethodGet, "/permissions", roleshandler.PermissionsHandler(svcs.RoleSvc))

			r.Route("/faculties", facultieshandler.FacultyRoutes(svcs.FacultySvc))
			r.Route("/study-programs", facultieshandler.StudyProgramRoutes(svcs.FacultySvc))
			r.Route("/lecturers", lecturershandler.Routes(svcs.LecturerSvc, lecturersvc.SortColumns()))
			r.Route("/students", studentshandler.Routes(svcs.StudentSvc, studentsvc.SortColumns()))
			r.Route("/rooms", roomshandler.Routes(svcs.RoomSvc, roomsvc.SortColumns()))
		})
	})

	r.NotFound(httpx.NotFound)
	r.MethodNotAllowed(httpx.MethodNotAllowed)
	return r
}
