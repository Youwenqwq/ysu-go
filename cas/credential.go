package cas

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/Youwenqwq/ysu-go/internal/httpx"
)

// Credential stores serializable CAS-domain cookies (CASTGC, MFA fingerprint, etc.)
// scoped to cer.ysu.edu.cn (/ and /authserver*).
type Credential struct {
	Cookies []httpx.CookieEntry `json:"cookies"`
}

func isCASCookie(e httpx.CookieEntry) bool {
	if !strings.Contains(strings.ToLower(e.Domain), CasCookieDomain) {
		return false
	}
	return e.Path == "" || e.Path == "/" || strings.HasPrefix(e.Path, "/authserver")
}

// CredentialFromJar extracts CAS cookies from jar.
func CredentialFromJar(jar *httpx.Jar) Credential {
	all := jar.All()
	filtered := make([]httpx.CookieEntry, 0, len(all))
	for _, c := range all {
		if isCASCookie(c) {
			filtered = append(filtered, c)
		}
	}
	return Credential{Cookies: filtered}
}

// Apply installs the credential's cookies into jar.
func (c Credential) Apply(jar *httpx.Jar) {
	jar.Install(c.Cookies)
}

// HasTGC reports whether a non-empty CASTGC cookie is present.
func (c Credential) HasTGC() bool {
	for _, cookie := range c.Cookies {
		if cookie.Name == "CASTGC" && cookie.Value != "" {
			return true
		}
	}
	return false
}

// SaveFile writes the credential as JSON with 0600 permissions.
func (c Credential) SaveFile(path string) error {
	if path == "" {
		path = DefaultCredentialPath()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// LoadCredentialFile loads a Credential from JSON file.
func LoadCredentialFile(path string) (Credential, error) {
	if path == "" {
		path = DefaultCredentialPath()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Credential{}, err
	}
	var cred Credential
	if err := json.Unmarshal(data, &cred); err != nil {
		return Credential{}, err
	}
	return cred, nil
}
