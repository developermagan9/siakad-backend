// Package service hosts domain modules of the SIAKAD modular monolith.
//
// Active modules:
//   - auth:  login, session refresh/rotation, logout, request principal, password change/reset, sessions
//   - user:  user management for administrators (Super Admin)
//   - role:  roles and their permissions
//   - audit: append-only audit_log entries
//
// Planned domain modules (matching siakad-docs/03-arsitektur-sistem.md):
//   - master, curriculum, person, schedule, enrollment, attendance, grading, announcement, document,
//     importexport
//
// Boundary rule (mirroring his-backend, enforced by internal/architecture_test.go):
//   - Each module keeps storage access isolated in internal/storage/<module>.
//   - Service packages depend only on local storage interfaces + pkg/* + other services via explicit
//     interfaces declared in the consumer (e.g. user → credentialManager implemented by auth).
//   - Transactions travel in the context (mysqldb.Storage.WithTx), so one transaction can span
//     several modules, e.g. a user change and its audit entry.
package service
