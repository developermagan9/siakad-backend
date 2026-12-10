// Package student manages student records. Creating a student also creates the login account
// (username = NIM, role MAHASISWA) in the same transaction and starts its activation.
package student

import (
	"context"
	"errors"
	"strings"
	"time"

	studentstorage "github.com/example/siakad-backend/internal/storage/student"
	"github.com/example/siakad-backend/pkg/apperror"
	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	studentdto "github.com/example/siakad-backend/pkg/dto/student"
	userdto "github.com/example/siakad-backend/pkg/dto/user"
	"github.com/example/siakad-backend/pkg/ids"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/pagination"
	"github.com/example/siakad-backend/pkg/permission"
	"github.com/example/siakad-backend/pkg/principal"
)

const Module = "Student"

// Service manages students.
type Service struct {
	storage   storage
	accounts  accountManager
	activator activator
	audit     auditRecorder
	now       func() time.Time
}

func NewService(storageDB *mysqldb.Storage, accounts accountManager, act activator, audit auditRecorder, now func() time.Time) *Service {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{storage: studentstorage.NewStorage(storageDB), accounts: accounts, activator: act, audit: audit, now: now}
}

// SortColumns are the sortable fields of GET /students.
func SortColumns() map[string]string { return studentstorage.SortColumns }

// List returns one page of students.
func (svc *Service) List(ctx context.Context, params pagination.Params, studyProgramID string, entryYear int, status, advisorID string) (pagination.Page[studentdto.Summary], error) {
	empty := pagination.Page[studentdto.Summary]{}
	if studyProgramID != "" && !ids.Valid(studyProgramID) {
		return empty, apperror.FieldInvalid("studyProgramId", "ID program studi tidak valid.")
	}
	if advisorID != "" && !ids.Valid(advisorID) {
		return empty, apperror.FieldInvalid("advisorId", "ID dosen wali tidak valid.")
	}
	if status != "" && !validStatus(status) {
		return empty, apperror.FieldInvalid("status", "Status mahasiswa tidak dikenal.")
	}
	items, total, err := svc.storage.List(ctx, studentstorage.ListFilter{
		Page: params, StudyProgramID: studyProgramID, EntryYear: entryYear, Status: status, AdvisorID: advisorID,
	})
	if err != nil {
		return empty, err
	}
	return pagination.NewPage(items, params, total), nil
}

// Get returns one student (with account state, for administrators).
func (svc *Service) Get(ctx context.Context, id string) (*studentdto.Detail, error) {
	if !ids.Valid(id) {
		return nil, notFound()
	}
	d, err := svc.storage.Get(ctx, id, svc.now())
	if errors.Is(err, studentstorage.ErrNotFound) {
		return nil, notFound()
	}
	return d, err
}

// Mine returns the student record of the caller (self-service biodata).
func (svc *Service) Mine(ctx context.Context, p *principal.Principal) (*studentdto.Detail, error) {
	if p.StudentID == nil {
		return nil, apperror.NotFound("STUDENT_PROFILE_NOT_FOUND", "Akun ini tidak terhubung dengan data mahasiswa.")
	}
	d, err := svc.storage.GetByUserID(ctx, p.UserID, svc.now())
	if errors.Is(err, studentstorage.ErrNotFound) {
		return nil, apperror.NotFound("STUDENT_PROFILE_NOT_FOUND", "Akun ini tidak terhubung dengan data mahasiswa.")
	}
	if err != nil {
		return nil, err
	}
	d.Account = nil
	return d, nil
}

// Create adds a student and its login account, then starts activation: an emailed "set your
// password" link when the student has an email and mail is configured, otherwise a temporary
// password returned once for the administrator to hand over.
func (svc *Service) Create(ctx context.Context, actor *principal.Principal, req studentdto.CreateStudentRequest) (*studentdto.CreateResponse, error) {
	nim := strings.TrimSpace(req.NIM)
	rec := studentdto.Record{
		ID: ids.New(), NIM: nim, FullName: strings.TrimSpace(req.FullName), StudyProgramID: req.StudyProgramID,
		EntryYear: req.EntryYear, Status: string(studentdto.StatusActive), Gender: genderStr(req.Gender),
		BirthPlace: trimPtr(req.BirthPlace), BirthDate: trimPtr(req.BirthDate), Phone: trimPtr(req.Phone),
		Address: trimPtr(req.Address), AdvisorID: trimPtr(req.AdvisorID), ActorID: &actor.UserID,
	}
	email := trimPtr(req.Email)
	var activation studentdto.Activation
	var sendEmail func()

	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if err := svc.checkReferences(ctx, rec.StudyProgramID, rec.AdvisorID); err != nil {
			return err
		}
		if taken, err := svc.storage.NIMExists(ctx, nim); err != nil {
			return err
		} else if taken {
			return nimTaken()
		}
		userID, err := svc.accounts.CreateLinkedAccount(ctx, actor, userdto.LinkedAccount{
			Username: nim, FullName: rec.FullName, Email: email, RoleCode: permission.MahasiswaRole,
		})
		if err != nil {
			if apperror.HasCode(err, "USER_USERNAME_TAKEN") {
				return apperror.Conflict("STUDENT_NIM_TAKEN", "NIM sudah dipakai sebagai username akun lain.").
					WithField("nim", "NIM sudah dipakai sebagai username akun lain.")
			}
			return err
		}
		rec.UserID = userID
		if err := svc.storage.Insert(ctx, rec); err != nil {
			if errors.Is(err, studentstorage.ErrNIMTaken) {
				return nimTaken()
			}
			return err
		}
		activation, sendEmail, err = svc.startActivation(ctx, actor, userID, email)
		if err != nil {
			return err
		}
		return svc.record(ctx, actor, "STUDENT_CREATED", rec.ID, nil, snapshot(rec, email))
	})
	if err != nil {
		return nil, err
	}
	if sendEmail != nil {
		sendEmail()
	}
	detail, err := svc.Get(ctx, rec.ID)
	if err != nil {
		return nil, err
	}
	return &studentdto.CreateResponse{Student: *detail, Activation: activation}, nil
}

// Update edits a student (optimistic locking via version). Name and email are kept in sync with
// the login account. The NIM cannot change because it is the username.
func (svc *Service) Update(ctx context.Context, actor *principal.Principal, id string, req studentdto.UpdateStudentRequest) (*studentdto.Detail, error) {
	email := trimPtr(req.Email)
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if !ids.Valid(id) {
			return notFound()
		}
		row, err := svc.storage.GetForUpdate(ctx, id)
		if errors.Is(err, studentstorage.ErrNotFound) {
			return notFound()
		}
		if err != nil {
			return err
		}
		if row.Version != *req.Version {
			return apperror.VersionConflict()
		}
		before, err := svc.storage.Get(ctx, id, svc.now())
		if err != nil {
			return err
		}
		rec := studentdto.Record{
			ID: id, UserID: row.UserID, NIM: row.NIM, FullName: strings.TrimSpace(req.FullName),
			StudyProgramID: req.StudyProgramID, EntryYear: req.EntryYear, Status: string(req.Status),
			Gender: genderStr(req.Gender), BirthPlace: trimPtr(req.BirthPlace), BirthDate: trimPtr(req.BirthDate),
			Phone: trimPtr(req.Phone), Address: trimPtr(req.Address), AdvisorID: trimPtr(req.AdvisorID),
			ActorID: &actor.UserID, Version: *req.Version,
		}
		if err := svc.checkReferences(ctx, rec.StudyProgramID, rec.AdvisorID); err != nil {
			return err
		}
		if err := svc.storage.Update(ctx, rec); err != nil {
			if errors.Is(err, studentstorage.ErrVersionConflict) {
				return apperror.VersionConflict()
			}
			return err
		}
		if err := svc.accounts.UpdateLinkedAccount(ctx, actor, row.UserID, rec.FullName, email); err != nil {
			return err
		}
		before.Account = nil
		return svc.record(ctx, actor, "STUDENT_UPDATED", id, before, snapshot(rec, email))
	})
	if err != nil {
		return nil, err
	}
	return svc.Get(ctx, id)
}

// ResendActivation starts activation again (link expired, email changed, or temporary password lost).
func (svc *Service) ResendActivation(ctx context.Context, actor *principal.Principal, id string) (*studentdto.Activation, error) {
	var activation studentdto.Activation
	var sendEmail func()
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if !ids.Valid(id) {
			return notFound()
		}
		if _, err := svc.storage.GetForUpdate(ctx, id); errors.Is(err, studentstorage.ErrNotFound) {
			return notFound()
		} else if err != nil {
			return err
		}
		d, err := svc.storage.Get(ctx, id, svc.now())
		if err != nil {
			return err
		}
		activation, sendEmail, err = svc.startActivation(ctx, actor, d.UserID, d.Email)
		if err != nil {
			return err
		}
		return svc.record(ctx, actor, "STUDENT_ACTIVATION_RESENT", id, nil, map[string]any{"method": activation.Method})
	})
	if err != nil {
		return nil, err
	}
	if sendEmail != nil {
		sendEmail()
	}
	return &activation, nil
}

func (svc *Service) startActivation(ctx context.Context, actor *principal.Principal, userID string, email *string) (studentdto.Activation, func(), error) {
	if email != nil && svc.activator.ActivationEmailAvailable() {
		send, err := svc.activator.PrepareActivation(ctx, userID, &actor.UserID)
		if err != nil {
			return studentdto.Activation{}, nil, err
		}
		return studentdto.Activation{Method: studentdto.ActivationEmail, Email: email}, send, nil
	}
	temp, err := svc.activator.IssueTemporaryPassword(ctx, userID, &actor.UserID)
	if err != nil {
		return studentdto.Activation{}, nil, err
	}
	return studentdto.Activation{Method: studentdto.ActivationTemporaryPassword, Email: email, TemporaryPassword: &temp}, nil, nil
}

func (svc *Service) checkReferences(ctx context.Context, studyProgramID string, advisorID *string) error {
	ok, err := svc.storage.StudyProgramExists(ctx, studyProgramID)
	if err != nil {
		return err
	}
	if !ok {
		return apperror.FieldInvalid("studyProgramId", "Program studi tidak ditemukan.")
	}
	if advisorID != nil {
		ok, err := svc.storage.LecturerExists(ctx, *advisorID)
		if err != nil {
			return err
		}
		if !ok {
			return apperror.FieldInvalid("advisorId", "Dosen wali tidak ditemukan.")
		}
	}
	return nil
}

func (svc *Service) record(ctx context.Context, actor *principal.Principal, action, id string, before, after any) error {
	if svc.audit == nil {
		return nil
	}
	return svc.audit.Record(ctx, auditdto.Entry{ActorID: &actor.UserID, Action: action, Entity: "student", EntityID: id, Before: before, After: after})
}

func snapshot(r studentdto.Record, email *string) map[string]any {
	return map[string]any{
		"nim": r.NIM, "fullName": r.FullName, "email": email, "studyProgramId": r.StudyProgramID,
		"entryYear": r.EntryYear, "status": r.Status, "gender": r.Gender, "birthPlace": r.BirthPlace,
		"birthDate": r.BirthDate, "phone": r.Phone, "address": r.Address, "advisorId": r.AdvisorID,
	}
}

func validStatus(s string) bool {
	switch studentdto.StudentStatus(s) {
	case studentdto.StatusActive, studentdto.StatusLeave, studentdto.StatusGraduated, studentdto.StatusDroppedOut, studentdto.StatusInactive:
		return true
	}
	return false
}

func nimTaken() *apperror.Error {
	return apperror.Conflict("STUDENT_NIM_TAKEN", "NIM sudah terdaftar.").WithField("nim", "NIM sudah terdaftar.")
}

func notFound() *apperror.Error {
	return apperror.NotFound("STUDENT_NOT_FOUND", "Mahasiswa tidak ditemukan.")
}

func trimPtr(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

func genderStr(g *studentdto.Gender) *string {
	if g == nil {
		return nil
	}
	s := string(*g)
	return trimPtr(&s)
}
