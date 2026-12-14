package api

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/kunker002/dji-dock-mcp/internal/store"
)

// Admin is the admin console account (single user).
type Admin struct {
	Username string `json:"username"`
	Salt     string `json:"salt"`
	Hash     string `json:"hash"`
	Secret   string `json:"secret"` // token signing secret
}

const adminKey = "admin"

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func hashPassword(pw, salt string) string {
	k, _ := pbkdf2.Key(sha256.New, pw, []byte(salt), 120000, 32)
	return hex.EncodeToString(k)
}

// EnsureAdmin creates the admin account on first start. Returns the generated password if one was generated.
func EnsureAdmin(st *store.Store, username, password string) (string, error) {
	var a Admin
	found, err := st.GetSetting(adminKey, &a)
	if err != nil {
		return "", err
	}
	if found && a.Hash != "" {
		return "", nil
	}
	generated := ""
	if password == "" {
		password = randHex(6)
		generated = password
	}
	if username == "" {
		username = "admin"
	}
	a = Admin{Username: username, Salt: randHex(16), Secret: randHex(32)}
	a.Hash = hashPassword(password, a.Salt)
	return generated, st.PutSetting(adminKey, a)
}

// ResetAdminPassword overwrites the admin password (used by the -reset-admin flag / env).
func ResetAdminPassword(st *store.Store, password string) error {
	var a Admin
	if _, err := st.GetSetting(adminKey, &a); err != nil {
		return err
	}
	if a.Username == "" {
		a.Username = "admin"
	}
	a.Salt = randHex(16)
	a.Secret = randHex(32)
	a.Hash = hashPassword(password, a.Salt)
	return st.PutSetting(adminKey, a)
}

func (s *Server) admin() (Admin, error) {
	var a Admin
	_, err := s.svc.St.GetSetting(adminKey, &a)
	return a, err
}

func sign(secret, payload string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (s *Server) issueToken(a Admin) string {
	payload := fmt.Sprintf("%s|%d", a.Username, time.Now().Add(24*time.Hour).Unix())
	p := base64.RawURLEncoding.EncodeToString([]byte(payload))
	return p + "." + sign(a.Secret, p)
}

func (s *Server) verifyToken(tok string) (string, bool) {
	a, err := s.admin()
	if err != nil || a.Secret == "" {
		return "", false
	}
	p, sig, ok := strings.Cut(tok, ".")
	if !ok || subtle.ConstantTimeCompare([]byte(sign(a.Secret, p)), []byte(sig)) != 1 {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil {
		return "", false
	}
	user, expS, ok := strings.Cut(string(raw), "|")
	exp, _ := strconv.ParseInt(expS, 10, 64)
	if !ok || time.Now().Unix() > exp || user != a.Username {
		return "", false
	}
	return user, true
}
