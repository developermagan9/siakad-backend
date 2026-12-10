// Package faculty manages faculties and their study programs.
package faculty

import (
	"context"
	"errors"
	"fmt"
	"strings"

	facultystorage "github.com/example/siakad-backend/internal/storage/faculty"
	"github.com/example/siakad-backend/pkg/apperror"
	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	facultydto "github.com/example/siakad-backend/pkg/dto/faculty"
	"github.com/example/siakad-backend/pkg/ids"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/principal"
)

const Module = "Faculty"

// Service manages faculties and study programs.
type Service struct {
	storage storage
	audit   auditRecorder
}

func NewService(storageDB *mysqldb.Storage, audit auditRecorder) *Service {
	return &Service{storage: facultystorage.NewStorage(storageDB), audit: audit}
}

// Faculties returns every faculty with its study programs.
func (svc *Service) Faculties(ctx context.Context) ([]facultydto.Faculty, error) {
	return svc.storage.ListFaculties(ctx)
}

// StudyPrograms returns study programs, optionally of one faculty.
func (svc *Service) StudyPrograms(ctx context.Context, facultyID string) ([]facultydto.StudyProgram, error) {
	if facultyID != "" && !ids.Valid(facultyID) {
		return nil, apperror.FieldInvalid("facultyId", "ID fakultas tidak valid.")
	}
	return svc.storage.ListStudyPrograms(ctx, facultyID)
}

func (svc *Service) CreateFaculty(ctx context.Context, actor *principal.Principal, req facultydto.CreateFacultyRequest) (*facultydto.Faculty, error) {
	id := ids.New()
	code, name := normCode(req.Code), strings.TrimSpace(req.Name)
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if err := svc.storage.InsertFaculty(ctx, id, code, name, &actor.UserID); err != nil {
			return mapErr(err, "Kode fakultas sudah dipakai.")
		}
		return svc.record(ctx, actor, "FACULTY_CREATED", "faculty", id, nil, map[string]any{"code": code, "name": name})
	})
	if err != nil {
		return nil, err
	}
	return svc.storage.GetFaculty(ctx, id, false)
}

func (svc *Service) UpdateFaculty(ctx context.Context, actor *principal.Principal, id string, req facultydto.UpdateFacultyRequest) (*facultydto.Faculty, error) {
	code, name := normCode(req.Code), strings.TrimSpace(req.Name)
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		before, err := svc.lockFaculty(ctx, id)
		if err != nil {
			return err
		}
		if before.Version != *req.Version {
			return apperror.VersionConflict()
		}
		if err := svc.storage.UpdateFaculty(ctx, id, code, name, *req.Version, &actor.UserID); err != nil {
			return mapErr(err, "Kode fakultas sudah dipakai.")
		}
		return svc.record(ctx, actor, "FACULTY_UPDATED", "faculty", id,
			map[string]any{"code": before.Code, "name": before.Name}, map[string]any{"code": code, "name": name})
	})
	if err != nil {
		return nil, err
	}
	return svc.storage.GetFaculty(ctx, id, false)
}

func (svc *Service) DeleteFaculty(ctx context.Context, actor *principal.Principal, id string) error {
	return svc.storage.WithTx(ctx, func(ctx context.Context) error {
		before, err := svc.lockFaculty(ctx, id)
		if err != nil {
			return err
		}
		if len(before.StudyPrograms) > 0 {
			return apperror.Conflict("FACULTY_IN_USE", fmt.Sprintf(
				"Fakultas masih memiliki %d program studi. Hapus atau pindahkan program studinya terlebih dahulu.", len(before.StudyPrograms)))
		}
		if err := svc.storage.DeleteFaculty(ctx, id); err != nil {
			return err
		}
		return svc.record(ctx, actor, "FACULTY_DELETED", "faculty", id, map[string]any{"code": before.Code, "name": before.Name}, nil)
	})
}

func (svc *Service) CreateStudyProgram(ctx context.Context, actor *principal.Principal, req facultydto.CreateStudyProgramRequest) (*facultydto.StudyProgram, error) {
	id := ids.New()
	code, name := normCode(req.Code), strings.TrimSpace(req.Name)
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if _, err := svc.storage.GetFaculty(ctx, req.FacultyID, false); errors.Is(err, facultystorage.ErrNotFound) {
			return apperror.FieldInvalid("facultyId", "Fakultas tidak ditemukan.")
		} else if err != nil {
			return err
		}
		if err := svc.storage.InsertStudyProgram(ctx, id, req.FacultyID, code, name, string(req.Level), &actor.UserID); err != nil {
			return mapErr(err, "Kode program studi sudah dipakai.")
		}
		return svc.record(ctx, actor, "STUDY_PROGRAM_CREATED", "study_program", id, nil,
			map[string]any{"facultyId": req.FacultyID, "code": code, "name": name, "level": req.Level})
	})
	if err != nil {
		return nil, err
	}
	return svc.storage.GetStudyProgram(ctx, id, false)
}

func (svc *Service) UpdateStudyProgram(ctx context.Context, actor *principal.Principal, id string, req facultydto.UpdateStudyProgramRequest) (*facultydto.StudyProgram, error) {
	code, name := normCode(req.Code), strings.TrimSpace(req.Name)
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		before, err := svc.lockStudyProgram(ctx, id)
		if err != nil {
			return err
		}
		if before.Version != *req.Version {
			return apperror.VersionConflict()
		}
		if _, err := svc.storage.GetFaculty(ctx, req.FacultyID, false); errors.Is(err, facultystorage.ErrNotFound) {
			return apperror.FieldInvalid("facultyId", "Fakultas tidak ditemukan.")
		} else if err != nil {
			return err
		}
		if err := svc.storage.UpdateStudyProgram(ctx, id, req.FacultyID, code, name, string(req.Level), *req.Version, &actor.UserID); err != nil {
			return mapErr(err, "Kode program studi sudah dipakai.")
		}
		return svc.record(ctx, actor, "STUDY_PROGRAM_UPDATED", "study_program", id,
			map[string]any{"facultyId": before.FacultyID, "code": before.Code, "name": before.Name, "level": before.Level},
			map[string]any{"facultyId": req.FacultyID, "code": code, "name": name, "level": req.Level})
	})
	if err != nil {
		return nil, err
	}
	return svc.storage.GetStudyProgram(ctx, id, false)
}

func (svc *Service) DeleteStudyProgram(ctx context.Context, actor *principal.Principal, id string) error {
	return svc.storage.WithTx(ctx, func(ctx context.Context) error {
		before, err := svc.lockStudyProgram(ctx, id)
		if err != nil {
			return err
		}
		if before.StudentCount > 0 || before.LecturerCount > 0 {
			return apperror.Conflict("STUDY_PROGRAM_IN_USE", fmt.Sprintf(
				"Program studi masih dipakai oleh %d mahasiswa dan %d dosen.", before.StudentCount, before.LecturerCount))
		}
		if err := svc.storage.DeleteStudyProgram(ctx, id); err != nil {
			return err
		}
		return svc.record(ctx, actor, "STUDY_PROGRAM_DELETED", "study_program", id,
			map[string]any{"code": before.Code, "name": before.Name}, nil)
	})
}

func (svc *Service) lockFaculty(ctx context.Context, id string) (*facultydto.Faculty, error) {
	if !ids.Valid(id) {
		return nil, apperror.NotFound("FACULTY_NOT_FOUND", "Fakultas tidak ditemukan.")
	}
	f, err := svc.storage.GetFaculty(ctx, id, true)
	if errors.Is(err, facultystorage.ErrNotFound) {
		return nil, apperror.NotFound("FACULTY_NOT_FOUND", "Fakultas tidak ditemukan.")
	}
	return f, err
}

func (svc *Service) lockStudyProgram(ctx context.Context, id string) (*facultydto.StudyProgram, error) {
	if !ids.Valid(id) {
		return nil, apperror.NotFound("STUDY_PROGRAM_NOT_FOUND", "Program studi tidak ditemukan.")
	}
	sp, err := svc.storage.GetStudyProgram(ctx, id, true)
	if errors.Is(err, facultystorage.ErrNotFound) {
		return nil, apperror.NotFound("STUDY_PROGRAM_NOT_FOUND", "Program studi tidak ditemukan.")
	}
	return sp, err
}

func (svc *Service) record(ctx context.Context, actor *principal.Principal, action, entity, id string, before, after any) error {
	if svc.audit == nil {
		return nil
	}
	return svc.audit.Record(ctx, auditdto.Entry{ActorID: &actor.UserID, Action: action, Entity: entity, EntityID: id, Before: before, After: after})
}

func mapErr(err error, codeTakenMsg string) error {
	switch {
	case errors.Is(err, facultystorage.ErrCodeTaken):
		return apperror.Conflict("CODE_TAKEN", codeTakenMsg).WithField("code", codeTakenMsg)
	case errors.Is(err, facultystorage.ErrVersionConflict):
		return apperror.VersionConflict()
	default:
		return err
	}
}

func normCode(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }
