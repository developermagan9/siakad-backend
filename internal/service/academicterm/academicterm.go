// Package academicterm manages periode akademik (tahun akademik + semester), termasuk periode aktif
// yang dipakai modul jadwal, KRS, dan nilai.
package academicterm

import (
	"context"
	"errors"
	"time"

	termstorage "github.com/example/siakad-backend/internal/storage/academicterm"
	"github.com/example/siakad-backend/pkg/apperror"
	termdto "github.com/example/siakad-backend/pkg/dto/academicterm"
	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	"github.com/example/siakad-backend/pkg/ids"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/pagination"
	"github.com/example/siakad-backend/pkg/principal"
)

const Module = "AcademicTerm"

// Service manages academic terms.
type Service struct {
	storage storage
	audit   auditRecorder
	now     func() time.Time
	loc     *time.Location
}

// NewService creates the service. now overrides the clock (tes integrasi); nil berarti time.Now.
// Status KRS dihitung dengan tanggal di zona waktu kampus (general.timezone, default Asia/Jakarta).
func NewService(storageDB *mysqldb.Storage, audit auditRecorder, now func() time.Time) *Service {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	loc := storageDB.Location
	if loc == nil {
		loc = time.UTC
	}
	return &Service{storage: termstorage.NewStorage(storageDB), audit: audit, now: now, loc: loc}
}

// SortColumns are the sortable fields of GET /academic-terms.
func SortColumns() map[string]string { return termstorage.SortColumns }

// List returns one page of academic terms.
func (svc *Service) List(ctx context.Context, params pagination.Params, startYear int, semester string) (pagination.Page[termdto.AcademicTerm], error) {
	switch termdto.Semester(semester) {
	case "", termdto.SemesterGanjil, termdto.SemesterGenap, termdto.SemesterPendek:
	default:
		return pagination.Page[termdto.AcademicTerm]{}, apperror.FieldInvalid("semester", "Semester harus GANJIL, GENAP, atau PENDEK.")
	}
	if startYear != 0 && (startYear < 2000 || startYear > 2100) {
		return pagination.Page[termdto.AcademicTerm]{}, apperror.FieldInvalid("startYear", "Tahun harus 2000–2100.")
	}
	items, total, err := svc.storage.List(ctx, termstorage.ListFilter{Page: params, StartYear: startYear, Semester: semester})
	if err != nil {
		return pagination.Page[termdto.AcademicTerm]{}, err
	}
	today := svc.today()
	for i := range items {
		svc.fill(&items[i], today)
	}
	return pagination.NewPage(items, params, total), nil
}

// Get returns one academic term.
func (svc *Service) Get(ctx context.Context, id string) (*termdto.AcademicTerm, error) {
	if !ids.Valid(id) {
		return nil, notFound()
	}
	t, err := svc.storage.Get(ctx, id, false)
	if errors.Is(err, termstorage.ErrNotFound) {
		return nil, notFound()
	}
	if err != nil {
		return nil, err
	}
	svc.fill(t, svc.today())
	return t, nil
}

// Active returns the active academic term (404 ACTIVE_ACADEMIC_TERM_NOT_FOUND bila belum ada).
func (svc *Service) Active(ctx context.Context) (*termdto.AcademicTerm, error) {
	t, err := svc.storage.GetActive(ctx, false)
	if errors.Is(err, termstorage.ErrNotFound) {
		return nil, apperror.NotFound("ACTIVE_ACADEMIC_TERM_NOT_FOUND", "Belum ada periode akademik yang aktif.")
	}
	if err != nil {
		return nil, err
	}
	svc.fill(t, svc.today())
	return t, nil
}

// Create adds an academic term. Periode baru selalu tidak aktif; aktifkan lewat Activate.
func (svc *Service) Create(ctx context.Context, actor *principal.Principal, req termdto.CreateAcademicTermRequest) (*termdto.AcademicTerm, error) {
	rec := termdto.Record{
		ID: ids.New(), StartYear: req.StartYear, Semester: req.Semester, StartDate: req.StartDate, EndDate: req.EndDate,
		KrsStartDate: emptyToNil(req.KrsStartDate), KrsEndDate: emptyToNil(req.KrsEndDate), ActorID: &actor.UserID,
	}
	if err := validateDates(rec.StartDate, rec.EndDate, rec.KrsStartDate, rec.KrsEndDate); err != nil {
		return nil, err
	}
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if err := svc.storage.Insert(ctx, rec); err != nil {
			return mapErr(err, rec)
		}
		return svc.record(ctx, actor, "ACADEMIC_TERM_CREATED", rec.ID, nil, snapshot(rec))
	})
	if err != nil {
		return nil, err
	}
	return svc.Get(ctx, rec.ID)
}

// Update changes an academic term (optimistic locking lewat version).
func (svc *Service) Update(ctx context.Context, actor *principal.Principal, id string, req termdto.UpdateAcademicTermRequest) (*termdto.AcademicTerm, error) {
	rec := termdto.Record{
		ID: id, StartYear: req.StartYear, Semester: req.Semester, StartDate: req.StartDate, EndDate: req.EndDate,
		KrsStartDate: emptyToNil(req.KrsStartDate), KrsEndDate: emptyToNil(req.KrsEndDate),
		ActorID: &actor.UserID, Version: *req.Version,
	}
	if err := validateDates(rec.StartDate, rec.EndDate, rec.KrsStartDate, rec.KrsEndDate); err != nil {
		return nil, err
	}
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		before, err := svc.lock(ctx, id)
		if err != nil {
			return err
		}
		if before.Version != rec.Version {
			return apperror.VersionConflict()
		}
		if err := svc.storage.Update(ctx, rec); err != nil {
			return mapErr(err, rec)
		}
		return svc.record(ctx, actor, "ACADEMIC_TERM_UPDATED", id, termSnapshot(before), snapshot(rec))
	})
	if err != nil {
		return nil, err
	}
	return svc.Get(ctx, id)
}

// Activate makes the term the only active one. Periode aktif lama dikunci dan dinonaktifkan lebih
// dulu dalam transaksi yang sama, sehingga tidak pernah ada dua periode aktif dan dua admin yang
// menekan "Aktifkan" bersamaan dijalankan berurutan. Mengaktifkan periode yang sudah aktif tidak
// mengubah apa pun.
func (svc *Service) Activate(ctx context.Context, actor *principal.Principal, id string) (*termdto.AcademicTerm, error) {
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		current, err := svc.storage.GetActive(ctx, true)
		if err != nil && !errors.Is(err, termstorage.ErrNotFound) {
			return err
		}
		target, err := svc.lock(ctx, id)
		if err != nil {
			return err
		}
		if target.IsActive {
			return nil
		}
		var previous *string
		if current != nil {
			previous = &current.ID
			if err := svc.storage.SetActive(ctx, current.ID, false, &actor.UserID); err != nil {
				return mapErr(err, termdto.Record{})
			}
		}
		if err := svc.storage.SetActive(ctx, id, true, &actor.UserID); err != nil {
			return mapErr(err, termdto.Record{})
		}
		return svc.record(ctx, actor, "ACADEMIC_TERM_ACTIVATED", id,
			map[string]any{"activeTermId": previous}, map[string]any{"activeTermId": id, "code": target.Code})
	})
	if err != nil {
		return nil, err
	}
	return svc.Get(ctx, id)
}

// Delete removes an academic term. Periode aktif tidak dapat dihapus.
//
// Catatan untuk modul berikutnya: begitu kelas/KRS mereferensikan academic_term, tolak juga
// penghapusan periode yang sudah dipakai (pola FACULTY_IN_USE di service/faculty).
func (svc *Service) Delete(ctx context.Context, actor *principal.Principal, id string) error {
	return svc.storage.WithTx(ctx, func(ctx context.Context) error {
		before, err := svc.lock(ctx, id)
		if err != nil {
			return err
		}
		if before.IsActive {
			return apperror.Conflict("ACADEMIC_TERM_ACTIVE", "Periode yang sedang aktif tidak dapat dihapus. Aktifkan periode lain terlebih dahulu.")
		}
		if err := svc.storage.Delete(ctx, id); err != nil {
			return err
		}
		return svc.record(ctx, actor, "ACADEMIC_TERM_DELETED", id, termSnapshot(before), nil)
	})
}

func (svc *Service) lock(ctx context.Context, id string) (*termdto.AcademicTerm, error) {
	if !ids.Valid(id) {
		return nil, notFound()
	}
	t, err := svc.storage.Get(ctx, id, true)
	if errors.Is(err, termstorage.ErrNotFound) {
		return nil, notFound()
	}
	return t, err
}

// today is the current date (YYYY-MM-DD) in the campus timezone.
func (svc *Service) today() string {
	return svc.now().In(svc.loc).Format(termdto.DateLayout)
}

func (svc *Service) fill(t *termdto.AcademicTerm, today string) {
	t.KrsStatus = krsStatus(t.KrsStartDate, t.KrsEndDate, today)
}

func (svc *Service) record(ctx context.Context, actor *principal.Principal, action, id string, before, after any) error {
	if svc.audit == nil {
		return nil
	}
	return svc.audit.Record(ctx, auditdto.Entry{ActorID: &actor.UserID, Action: action, Entity: "academic_term", EntityID: id, Before: before, After: after})
}

func snapshot(r termdto.Record) map[string]any {
	return map[string]any{"startYear": r.StartYear, "semester": r.Semester, "startDate": r.StartDate,
		"endDate": r.EndDate, "krsStartDate": r.KrsStartDate, "krsEndDate": r.KrsEndDate}
}

func termSnapshot(t *termdto.AcademicTerm) map[string]any {
	return map[string]any{"code": t.Code, "startYear": t.StartYear, "semester": t.Semester, "startDate": t.StartDate,
		"endDate": t.EndDate, "krsStartDate": t.KrsStartDate, "krsEndDate": t.KrsEndDate, "isActive": t.IsActive}
}

// mapErr translates storage errors into API errors with stable codes (dipakai frontend).
func mapErr(err error, rec termdto.Record) error {
	switch {
	case errors.Is(err, termstorage.ErrPeriodTaken):
		msg := "Periode " + termdto.TermName(rec.Semester, rec.StartYear) + " sudah ada."
		return apperror.Conflict("ACADEMIC_TERM_EXISTS", msg).WithField("semester", msg)
	case errors.Is(err, termstorage.ErrActiveTaken):
		return apperror.Conflict("ACADEMIC_TERM_ACTIVE_CHANGED", "Periode aktif baru saja diganti pengguna lain. Muat ulang halaman lalu coba lagi.")
	case errors.Is(err, termstorage.ErrVersionConflict):
		return apperror.VersionConflict()
	default:
		return err
	}
}

func notFound() *apperror.Error {
	return apperror.NotFound("ACADEMIC_TERM_NOT_FOUND", "Periode akademik tidak ditemukan.")
}
