// Package lecturer manages lecturers (dosen), who can be academic advisors of students.
package lecturer

import (
	"context"
	"errors"
	"strings"

	lecturerstorage "github.com/example/siakad-backend/internal/storage/lecturer"
	"github.com/example/siakad-backend/pkg/apperror"
	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	lecturerdto "github.com/example/siakad-backend/pkg/dto/lecturer"
	"github.com/example/siakad-backend/pkg/ids"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/pagination"
	"github.com/example/siakad-backend/pkg/principal"
)

const Module = "Lecturer"

// Service manages lecturers.
type Service struct {
	storage storage
	audit   auditRecorder
}

func NewService(storageDB *mysqldb.Storage, audit auditRecorder) *Service {
	return &Service{storage: lecturerstorage.NewStorage(storageDB), audit: audit}
}

// SortColumns are the sortable fields of GET /lecturers.
func SortColumns() map[string]string { return lecturerstorage.SortColumns }

// List returns one page of lecturers.
func (svc *Service) List(ctx context.Context, params pagination.Params, studyProgramID, status string) (pagination.Page[lecturerdto.Lecturer], error) {
	if studyProgramID != "" && !ids.Valid(studyProgramID) {
		return pagination.Page[lecturerdto.Lecturer]{}, apperror.FieldInvalid("studyProgramId", "ID program studi tidak valid.")
	}
	switch lecturerdto.LecturerStatus(status) {
	case "", lecturerdto.StatusActive, lecturerdto.StatusInactive:
	default:
		return pagination.Page[lecturerdto.Lecturer]{}, apperror.FieldInvalid("status", "Status harus ACTIVE atau INACTIVE.")
	}
	items, total, err := svc.storage.List(ctx, lecturerstorage.ListFilter{Page: params, StudyProgramID: studyProgramID, Status: status})
	if err != nil {
		return pagination.Page[lecturerdto.Lecturer]{}, err
	}
	return pagination.NewPage(items, params, total), nil
}

// Get returns one lecturer.
func (svc *Service) Get(ctx context.Context, id string) (*lecturerdto.Lecturer, error) {
	if !ids.Valid(id) {
		return nil, notFound()
	}
	l, err := svc.storage.Get(ctx, id, false)
	if errors.Is(err, lecturerstorage.ErrNotFound) {
		return nil, notFound()
	}
	return l, err
}

func (svc *Service) Create(ctx context.Context, actor *principal.Principal, req lecturerdto.CreateLecturerRequest) (*lecturerdto.Lecturer, error) {
	rec := lecturerdto.Record{
		ID: ids.New(), NIDN: trimPtr(req.NIDN), FullName: strings.TrimSpace(req.FullName), Email: trimPtr(req.Email),
		StudyProgramID: trimPtr(req.StudyProgramID), Status: lecturerdto.StatusActive, ActorID: &actor.UserID,
	}
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if err := svc.checkStudyProgram(ctx, rec.StudyProgramID); err != nil {
			return err
		}
		if err := svc.storage.Insert(ctx, rec); err != nil {
			return mapErr(err)
		}
		return svc.record(ctx, actor, "LECTURER_CREATED", rec.ID, nil, snapshot(rec))
	})
	if err != nil {
		return nil, err
	}
	return svc.Get(ctx, rec.ID)
}

func (svc *Service) Update(ctx context.Context, actor *principal.Principal, id string, req lecturerdto.UpdateLecturerRequest) (*lecturerdto.Lecturer, error) {
	rec := lecturerdto.Record{
		ID: id, NIDN: trimPtr(req.NIDN), FullName: strings.TrimSpace(req.FullName), Email: trimPtr(req.Email),
		StudyProgramID: trimPtr(req.StudyProgramID), Status: req.Status, ActorID: &actor.UserID, Version: *req.Version,
	}
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if !ids.Valid(id) {
			return notFound()
		}
		before, err := svc.storage.Get(ctx, id, true)
		if errors.Is(err, lecturerstorage.ErrNotFound) {
			return notFound()
		}
		if err != nil {
			return err
		}
		if before.Version != rec.Version {
			return apperror.VersionConflict()
		}
		if err := svc.checkStudyProgram(ctx, rec.StudyProgramID); err != nil {
			return err
		}
		if err := svc.storage.Update(ctx, rec); err != nil {
			return mapErr(err)
		}
		return svc.record(ctx, actor, "LECTURER_UPDATED", id, before, snapshot(rec))
	})
	if err != nil {
		return nil, err
	}
	return svc.Get(ctx, id)
}

func (svc *Service) checkStudyProgram(ctx context.Context, id *string) error {
	if id == nil {
		return nil
	}
	ok, err := svc.storage.StudyProgramExists(ctx, *id)
	if err != nil {
		return err
	}
	if !ok {
		return apperror.FieldInvalid("studyProgramId", "Program studi tidak ditemukan.")
	}
	return nil
}

func (svc *Service) record(ctx context.Context, actor *principal.Principal, action, id string, before, after any) error {
	if svc.audit == nil {
		return nil
	}
	return svc.audit.Record(ctx, auditdto.Entry{ActorID: &actor.UserID, Action: action, Entity: "lecturer", EntityID: id, Before: before, After: after})
}

func snapshot(r lecturerdto.Record) map[string]any {
	return map[string]any{"nidn": r.NIDN, "fullName": r.FullName, "email": r.Email, "studyProgramId": r.StudyProgramID, "status": r.Status}
}

func mapErr(err error) error {
	switch {
	case errors.Is(err, lecturerstorage.ErrNIDNTaken):
		return apperror.Conflict("LECTURER_NIDN_TAKEN", "NIDN sudah dipakai dosen lain.").WithField("nidn", "NIDN sudah dipakai.")
	case errors.Is(err, lecturerstorage.ErrVersionConflict):
		return apperror.VersionConflict()
	default:
		return err
	}
}

func notFound() *apperror.Error {
	return apperror.NotFound("LECTURER_NOT_FOUND", "Dosen tidak ditemukan.")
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
