// Command admin performs one-off administrative tasks against the SIAKAD database.
//
//	SIAKAD_ADMIN_PASSWORD='...' go run ./cmd/admin create-superadmin \
//	    --username superadmin --full-name "Super Admin" --email admin@kampus.ac.id
//
// The password is read from SIAKAD_ADMIN_PASSWORD (or stdin when unset) so it never appears in the
// process list. The new account must change its password at first login.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/example/siakad-backend/internal/application"
	"github.com/example/siakad-backend/pkg/appinfo"
	"github.com/example/siakad-backend/pkg/config"
	"github.com/example/siakad-backend/pkg/logger"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 || args[0] != "create-superadmin" {
		fmt.Fprintln(os.Stderr, "Pemakaian: admin create-superadmin --username U --full-name N [--email E] [--if-not-exists]")
		return 2
	}
	fs := flag.NewFlagSet("create-superadmin", flag.ContinueOnError)
	username := fs.String("username", "", "username (boleh NIM/NIP)")
	fullName := fs.String("full-name", "", "nama lengkap")
	email := fs.String("email", "", "email (opsional, dipakai untuk lupa kata sandi)")
	ifNotExists := fs.Bool("if-not-exists", false, "lewati tanpa error bila username sudah ada")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if strings.TrimSpace(*username) == "" || strings.TrimSpace(*fullName) == "" {
		fmt.Fprintln(os.Stderr, "--username dan --full-name wajib diisi")
		return 2
	}

	password := os.Getenv("SIAKAD_ADMIN_PASSWORD")
	if password == "" {
		fmt.Fprint(os.Stderr, "Kata sandi awal: ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		password = strings.TrimRight(line, "\r\n")
	}

	cfg, err := config.Get()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gagal memuat konfigurasi: %v\n", err)
		return 1
	}
	log, err := logger.New("WARN", "console")
	if err != nil {
		fmt.Fprintf(os.Stderr, "gagal membuat logger: %v\n", err)
		return 1
	}
	deps, err := application.BuildDependencies(cfg, log, appinfo.AppInfo{AppName: "siakad-admin"}, "cli")
	if err != nil {
		fmt.Fprintf(os.Stderr, "gagal terhubung ke database: %v\n", err)
		return 1
	}
	defer deps.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var emailPtr *string
	if e := strings.TrimSpace(*email); e != "" {
		emailPtr = &e
	}
	created, err := deps.AppServiceList.UserSvc.CreateSuperAdmin(ctx, *username, *fullName, emailPtr, password, *ifNotExists)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gagal membuat Super Admin: %v\n", err)
		return 1
	}
	if !created {
		fmt.Printf("Username %q sudah ada; tidak ada perubahan.\n", *username)
		return 0
	}
	fmt.Printf("Super Admin %q dibuat. Kata sandi wajib diganti saat login pertama.\n", *username)
	return 0
}
