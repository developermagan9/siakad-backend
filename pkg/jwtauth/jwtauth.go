package jwtauth

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var (
	ErrNoTokenFound = errors.New("no token found")
	ErrUnauthorized = errors.New("token is unauthorized")
	ErrExpired      = errors.New("token is expired")
)

const issuer = "siakad-backend"

// Claims are the SIAKAD access token claims. Roles and permissions are deliberately NOT in the
// token: they are loaded from the database on every request so changes apply immediately.
type Claims struct {
	UserID    string `json:"userId"`
	Username  string `json:"username"`
	SessionID string `json:"sid"`
	jwt.RegisteredClaims
}

// JWTAuth signs and verifies JWT access tokens.
type JWTAuth struct {
	secret []byte
	method jwt.SigningMethod
}

// New creates a JWTAuth instance using HMAC signing (HS256/HS384/HS512).
func New(alg, secret string) (*JWTAuth, error) {
	if strings.TrimSpace(secret) == "" {
		return nil, fmt.Errorf("jwt secret must not be empty")
	}
	var method jwt.SigningMethod
	switch strings.ToUpper(strings.TrimSpace(alg)) {
	case "", "HS256":
		method = jwt.SigningMethodHS256
	case "HS384":
		method = jwt.SigningMethodHS384
	case "HS512":
		method = jwt.SigningMethodHS512
	default:
		return nil, fmt.Errorf("unsupported jwt algorithm %q", alg)
	}
	return &JWTAuth{secret: []byte(secret), method: method}, nil
}

// Issue signs an access token for the user/session valid for ttl.
func (ja *JWTAuth) Issue(userID, username, sessionID, tokenID string, now time.Time, ttl time.Duration) (string, error) {
	claims := Claims{
		UserID:    userID,
		Username:  username,
		SessionID: sessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        tokenID,
			Issuer:    issuer,
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	return jwt.NewWithClaims(ja.method, claims).SignedString(ja.secret)
}

// VerifyToken parses and validates a JWT string.
func (ja *JWTAuth) VerifyToken(tokenString string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (any, error) {
		if t.Method.Alg() != ja.method.Alg() {
			return nil, ErrUnauthorized
		}
		return ja.secret, nil
	},
		jwt.WithTimeFunc(func() time.Time { return time.Now().UTC() }),
		jwt.WithIssuer(issuer),
		jwt.WithValidMethods([]string{ja.method.Alg()}),
	)
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return nil, ErrExpired
		}
		return nil, ErrUnauthorized
	}
	if !token.Valid || claims.UserID == "" || claims.SessionID == "" {
		return nil, ErrUnauthorized
	}
	return claims, nil
}

// BearerToken extracts the token from an "Authorization: Bearer <token>" header.
func BearerToken(r *http.Request) string {
	bearer := r.Header.Get("Authorization")
	if len(bearer) > 7 && strings.EqualFold(bearer[:7], "BEARER ") {
		return strings.TrimSpace(bearer[7:])
	}
	return ""
}
