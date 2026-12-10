// Package permission lists the RBAC permission codes checked by the backend. Every code here must
// also be registered in the permission table by a siakad-migrations script (see V4__seed_rbac.sql).
package permission

const (
	// SuperAdminRole implicitly holds every permission, including ones added in later migrations.
	SuperAdminRole = "SUPER_ADMIN"

	UserRead  = "user:read"
	UserWrite = "user:write"
	RoleRead  = "role:read"
	RoleWrite = "role:write"
)

// All returns every permission code known to this backend version.
func All() []string {
	return []string{UserRead, UserWrite, RoleRead, RoleWrite}
}
