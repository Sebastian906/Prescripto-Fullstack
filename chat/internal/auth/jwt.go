package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type Claims struct {
	UserID string `json:"id"`
	Role   string `json:"role"`
	jwt.RegisteredClaims
}

type Validator struct {
	current       []byte
	previous      []byte
	deadline      *time.Time
	adminEmail    string
	adminPassword string
}

func NewValidator(secret string) *Validator {
	return &Validator{current: []byte(secret)}
}

// NewValidatorWithRotation accepts current + previous until deadline (dual-accept window).
// Fail closed: a configured previous secret without a valid deadline is rejected.
func NewValidatorWithRotation(current, previous string, deadline time.Time) *Validator {
	v := &Validator{current: []byte(current), previous: []byte(previous)}
	if previous != "" && !deadline.IsZero() {
		d := deadline
		v.deadline = &d
	}
	return v
}

func (v *Validator) previousAccepted() bool {
	if len(v.previous) == 0 {
		return false
	}
	if v.deadline == nil {
		return false
	}
	return !time.Now().After(*v.deadline)
}

// func NewValidatorWithAdmin(secret, adminEmail, adminPassword string) *Validator {
// 	return &Validator{
// 		secret:        []byte(secret),
// 		adminEmail:    adminEmail,
// 		adminPassword: adminPassword,
// 	}
// }

func (v *Validator) Validate(tokenStr string) (*Claims, error) {
	tokenStr = stripBearer(tokenStr)
	if tokenStr == "" {
		return nil, errors.New("empty token")
	}

	var lastErr error
	for _, secret := range v.candidates() {
		var mapClaims jwt.MapClaims
		token, err := jwt.ParseWithClaims(tokenStr, &mapClaims, func(t *jwt.Token) (any, error) {
			if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
			}
			return secret, nil
		})
		if err == nil && token.Valid {
			userID, _ := mapClaims["id"].(string)
			if userID == "" {
				return nil, errors.New("token missing 'id' field")
			}
			role := "user"
			if r, ok := mapClaims["role"].(string); ok && r != "" {
				role = r
			}
			return &Claims{UserID: userID, Role: role}, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("invalid token: %w", lastErr)
}

func (v *Validator) ValidateAdmin(tokenStr string) (*Claims, error) {
	tokenStr = stripBearer(tokenStr)
	if tokenStr == "" {
		return nil, errors.New("empty admin token")
	}

	parts := strings.Split(tokenStr, ".")
	if len(parts) != 3 {
		return nil, errors.New("invalid token format")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("invalid token payload")
	}

	// Tokens emitidos por el backend para pacientes/doctores son objetos JSON
	// con "id". Solo se aceptan si además traen role "admin".
	var objectPayload map[string]any
	if err := json.Unmarshal(payloadBytes, &objectPayload); err == nil {
		for _, secret := range v.candidates() {
			var mapClaims jwt.MapClaims
			token, parseErr := jwt.ParseWithClaims(tokenStr, &mapClaims, func(t *jwt.Token) (any, error) {
				if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
					return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
				}
				return secret, nil
			})
			if parseErr != nil || !token.Valid {
				continue
			}

			role, _ := mapClaims["role"].(string)
			if role != "admin" {
				return nil, errors.New("admin role required")
			}

			userID, _ := mapClaims["id"].(string)

			if userID == "" {
				userID = "admin"
			}
			return &Claims{UserID: userID, Role: "admin"}, nil
		}
		return nil, errors.New("invalid token signature")
	}

	// El login admin del backend firma un payload string crudo:
	// ADMIN_EMAIL + ADMIN_PASSWORD. No es un objeto JSON.
	// Solo este formato puede usar el fallback legacy.
	if len(payloadBytes) == 0 {
		return nil, errors.New("invalid token payload")
	}

	message := parts[0] + "." + parts[1]
	for _, secret := range v.candidates() {
		expected := calculateHMAC(message, secret)
		if hmac.Equal([]byte(parts[2]), []byte(expected)) {
			return &Claims{UserID: "admin", Role: "admin"}, nil
		}
	}

	return nil, errors.New("invalid token signature")
}

func (v *Validator) candidates() [][]byte {
	if v.previousAccepted() {
		return [][]byte{v.current, v.previous}
	}
	return [][]byte{v.current}
}

func calculateHMAC(message string, secret []byte) string {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(message))
	signature := h.Sum(nil)
	return base64.RawURLEncoding.EncodeToString(signature)
}

func (v *Validator) ValidateAny(tokenStr, atoken string) (*Claims, error) {
	if tokenStr != "" {
		if c, err := v.Validate(tokenStr); err == nil {
			return c, nil
		}
	}
	if atoken != "" {
		return v.ValidateAdmin(atoken)
	}
	return nil, errors.New("no valid token provided")
}

func stripBearer(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "Bearer ") {
		return s[7:]
	}
	return s
}
