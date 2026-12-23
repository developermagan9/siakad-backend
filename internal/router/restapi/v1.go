package restrouter

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/example/siakad-backend/docs"
	"github.com/example/siakad-backend/internal/apidoc"
	"github.com/example/siakad-backend/internal/application"
	"github.com/example/siakad-backend/internal/httpx"
	"github.com/example/siakad-backend/internal/middleware"
	academictermshandler "github.com/example/siakad-backend/internal/router/restapi/academicterms"
	authhandler "github.com/example/siakad-backend/internal/router/restapi/auth"
	facultieshandler "github.com/example/siakad-backend/internal/router/restapi/faculties"
	lecturershandler "github.com/example/siakad-backend/internal/router/restapi/lecturers"
	mehandler "github.com/example/siakad-backend/internal/router/restapi/me"
	roleshandler "github.com/example/siakad-backend/internal/router/restapi/roles"
	roomshandler "github.com/example/siakad-backend/internal/router/restapi/rooms"
	studentshandler "github.com/example/siakad-backend/internal/router/restapi/students"
	usershandler "github.com/example/siakad-backend/internal/router/restapi/users"
	"github.com/example/siakad-backend/internal/router/servicestatus"
	academictermsvc "github.com/example/siakad-backend/internal/service/academicterm"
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
//	/academic-terms                 periode akademik (academic_term:*); GET /active: semua yang masuk
//	GET /me/student                 self-service biodata (student:read_own)
func buildVersionOne(deps *application.Dependencies, prefix string) (http.Handler, *apidoc.Doc) {
	mux := chi.NewRouter()
	svcs := deps.AppServiceList
	doc := apidoc.New(apidoc.Info{
		Title:       "SIAKAD API",
		Version:     deps.AppInfo.Version,
		Description: apiDescription,
		Tags: []apidoc.Tag{
			{Name: "Auth", Description: "Login, sesi, dan reset kata sandi (publik)"},
			{Name: "Me", Description: "Akun pengguna yang sedang masuk"},
			{Name: "Users", Description: "Manajemen pengguna"},
			{Name: "Roles", Description: "Peran dan izin"},
			{Name: "Status"},
			{Name: "Academic", Description: "Fakultas, program studi, dosen, dan mahasiswa"},
			{Name: "Rooms", Description: "Ruang kuliah"},
			{Name: "AcademicTerms", Description: "Periode akademik (tahun akademik dan semester)"},
		},
	})
	r := apidoc.NewRouter(mux, doc, prefix)

	mux.Get("/swagger", docs.ServeSwaggerUI)
	servicestatus.Route(deps.AppInfo)(r)
	r.Route("/auth", "Auth", authhandler.Routes(svcs.AuthSvc, deps.TokenAuth, deps.Cfg.IsProduction()))

	r.Group(func(r *apidoc.Router) {
		r.Use(middleware.Authenticate(deps.TokenAuth, svcs.AuthSvc))
		r.Route("/me", "Me", mehandler.Routes(mehandler.NewHandler(svcs.AuthSvc), studentshandler.MineRoute(svcs.StudentSvc)))

		r.Group(func(r *apidoc.Router) {
			r.Use(middleware.RequirePasswordChanged)
			r.DocErrors(http.StatusForbidden)

			r.Route("/users", "Users", usershandler.Routes(svcs.UserSvc, usersvc.SortColumns()))
			r.Route("/roles", "Roles", roleshandler.Routes(svcs.RoleSvc))
			roleshandler.PermissionsRoute(svcs.RoleSvc)(r)

			r.Route("/faculties", "Academic", facultieshandler.FacultyRoutes(svcs.FacultySvc))
			r.Route("/study-programs", "Academic", facultieshandler.StudyProgramRoutes(svcs.FacultySvc))
			r.Route("/lecturers", "Academic", lecturershandler.Routes(svcs.LecturerSvc, lecturersvc.SortColumns()))
			r.Route("/students", "Academic", studentshandler.Routes(svcs.StudentSvc, studentsvc.SortColumns()))
			r.Route("/rooms", "Rooms", roomshandler.Routes(svcs.RoomSvc, roomsvc.SortColumns()))
			r.Route("/academic-terms", "AcademicTerms", academictermshandler.Routes(svcs.TermSvc, academictermsvc.SortColumns()))
		})
	})

	mux.NotFound(httpx.NotFound)
	mux.MethodNotAllowed(httpx.MethodNotAllowed)
	return mux, doc
}

const apiDescription = `Backend API SIAKAD Universitas Sanata Dharma (Go / go-chi modular monolith).

Autentikasi: access token (JWT, 15 menit) dikirim sebagai ` + "`Authorization: Bearer <token>`" + `;
refresh token disimpan browser sebagai cookie HttpOnly ` + "`siakad_refresh_token`" + ` (path
` + "`/api/v1/auth`" + `) dan diputar setiap ` + "`POST /auth/refresh`" + `.

Error memakai RFC 7807 (` + "`application/problem+json`" + `) dengan ` + "`code`" + ` stabil dan ` + "`traceId`" + `.
`
