package validator

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/go-playground/validator/v10"

	"github.com/example/siakad-backend/pkg/problem"
)

var (
	validate        = validator.New(validator.WithRequiredStructEnabled())
	usernamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{2,99}$`)
	roleCodePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,49}$`)
	unitCodePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,19}$`)
	digitsPattern   = regexp.MustCompile(`^[0-9]+$`)
	nimPattern      = regexp.MustCompile(`^[A-Za-z0-9]{3,20}$`)
)

func init() {
	// Report JSON field names (fullName) instead of Go field names (FullName).
	validate.RegisterTagNameFunc(func(f reflect.StructField) string {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			return ""
		}
		if name == "" {
			return f.Name
		}
		return name
	})
	_ = validate.RegisterValidation("username", func(fl validator.FieldLevel) bool {
		return usernamePattern.MatchString(fl.Field().String())
	})
	_ = validate.RegisterValidation("rolecode", func(fl validator.FieldLevel) bool {
		return roleCodePattern.MatchString(fl.Field().String())
	})
	_ = validate.RegisterValidation("unitcode", func(fl validator.FieldLevel) bool {
		return unitCodePattern.MatchString(fl.Field().String())
	})
	_ = validate.RegisterValidation("digits", func(fl validator.FieldLevel) bool {
		return digitsPattern.MatchString(fl.Field().String())
	})
	_ = validate.RegisterValidation("nim", func(fl validator.FieldLevel) bool {
		return nimPattern.MatchString(fl.Field().String())
	})
}

// ValidateStruct validates s using struct tags and converts errors into RFC 7807 FieldError items
// with Indonesian messages.
func ValidateStruct(s any) []problem.FieldError {
	err := validate.Struct(s)
	if err == nil {
		return nil
	}

	var verrs validator.ValidationErrors
	if !errors.As(err, &verrs) {
		return []problem.FieldError{{Field: "_", Message: err.Error()}}
	}

	out := make([]problem.FieldError, 0, len(verrs))
	for _, fe := range verrs {
		out = append(out, problem.FieldError{Field: fieldPath(fe), Message: message(fe)})
	}
	return out
}

// fieldPath turns "LoginRequest.username" into "username" and keeps nested paths ("roleIds[0]").
func fieldPath(fe validator.FieldError) string {
	ns := fe.Namespace()
	if _, rest, ok := strings.Cut(ns, "."); ok {
		return rest
	}
	return fe.Field()
}

func message(fe validator.FieldError) string {
	switch fe.Tag() {
	case "required":
		return "Wajib diisi."
	case "email":
		return "Format email tidak valid."
	case "max":
		if fe.Kind() == reflect.Slice {
			return fmt.Sprintf("Maksimal %s item.", fe.Param())
		}
		return fmt.Sprintf("Maksimal %s karakter.", fe.Param())
	case "min":
		if fe.Kind() == reflect.Slice {
			return fmt.Sprintf("Minimal %s item.", fe.Param())
		}
		return fmt.Sprintf("Minimal %s karakter.", fe.Param())
	case "oneof":
		return fmt.Sprintf("Harus salah satu dari: %s.", strings.ReplaceAll(fe.Param(), " ", ", "))
	case "uuid":
		return "ID tidak valid."
	case "username":
		return "3–100 karakter: huruf, angka, titik, garis bawah, atau tanda hubung; diawali huruf/angka."
	case "rolecode":
		return "Huruf kapital, angka, dan garis bawah; diawali huruf (contoh: ADMIN_PRODI)."
	case "gte":
		return fmt.Sprintf("Minimal %s.", fe.Param())
	case "lte":
		return fmt.Sprintf("Maksimal %s.", fe.Param())
	case "unitcode":
		return "Huruf kapital, angka, garis bawah, atau tanda hubung; maksimal 20 karakter (contoh: FST)."
	case "digits":
		return "Hanya boleh angka."
	case "nim":
		return "3–20 karakter huruf atau angka."
	case "datetime":
		return "Format tanggal harus YYYY-MM-DD."
	default:
		return fmt.Sprintf("Tidak valid (aturan %s).", fe.Tag())
	}
}

func Pattern(tag string) string {
	switch tag {
	case "username":
		return usernamePattern.String()
	case "rolecode":
		return roleCodePattern.String()
	case "unitcode":
		return unitCodePattern.String()
	case "digits":
		return digitsPattern.String()
	case "nim":
		return nimPattern.String()
	}
	return ""
}
