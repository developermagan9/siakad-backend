// Package permission lists the RBAC permission codes checked by the backend. Every code here must
// also be registered in the permission table by a siakad-migrations script (see V4__seed_rbac.sql).
package permission

const (
	// SuperAdminRole implicitly holds every permission, including ones added in later migrations.
	SuperAdminRole = "SUPER_ADMIN"

	// MahasiswaRole is the built-in student role assigned when a student record is created.
	MahasiswaRole = "MAHASISWA"

	DosenRole = "DOSEN"

	UserRead  = "user:read"
	UserWrite = "user:write"
	RoleRead  = "role:read"
	RoleWrite = "role:write"

	FacultyRead   = "faculty:read" // faculties and study programs
	FacultyWrite  = "faculty:write"
	LecturerRead  = "lecturer:read"
	LecturerWrite = "lecturer:write"
	StudentRead   = "student:read" // every student
	StudentWrite  = "student:write"
	// StudentReadOwn is self-service: it only opens the holder's own student record.
	StudentReadOwn = "student:read_own"

	RoomRead  = "room:read" // ruang kuliah (siakad-migrations V10)
	RoomWrite = "room:write"

	// AcademicTermRead opens the list of academic terms (siakad-migrations V13). The active term
	// alone (GET /academic-terms/active) is readable by every signed-in user.
	AcademicTermRead  = "academic_term:read"
	AcademicTermWrite = "academic_term:write"
)

// All returns every permission code known to this backend version.
func All() []string {
	return []string{
		UserRead, UserWrite, RoleRead, RoleWrite,
		FacultyRead, FacultyWrite, LecturerRead, LecturerWrite,
		StudentRead, StudentWrite, StudentReadOwn,
		RoomRead, RoomWrite,
		AcademicTermRead, AcademicTermWrite,
	}
}
