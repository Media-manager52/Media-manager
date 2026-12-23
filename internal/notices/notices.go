package notices

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"math"
	"strings"
	"time"
)

// Notice is one owner-facing message shown at the top of Oversigt. Detail is
// plain Danish and says what the owner can do about it.
type Notice struct {
	Code   string `json:"code"`
	Level  string `json:"level"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Href   string `json:"href,omitempty"`
}

// Feed is the current notice list.
type Feed struct {
	Notices   []Notice  `json:"notices"`
	CheckedAt time.Time `json:"checked_at"`
}

// Condition is a notice plus its stable deduplication identity and the audit
// action used for notification destinations.
type Condition struct {
	Key    string
	Action string
	Notice
}

const (
	LevelWarning = "warning"
	LevelError   = "error"

	// Thresholds from the owner-notice specification.
	DiskLowPercent        = 10
	BackupMaxAge          = 26 * time.Hour
	IndexerFailingFor     = time.Hour
	CertificateExpiringIn = 10 * 24 * time.Hour
)

func condition(code, key, level, title, detail, href string) Condition {
	return Condition{
		Key:    code + ":" + key,
		Action: "notice." + code,
		Notice: Notice{Code: code, Level: level, Title: title, Detail: detail, Href: href},
	}
}

// DiskCondition reports a disk with less than 10 % free space.
func DiskCondition(label, path string, total, free uint64) (Condition, bool) {
	if total == 0 || free >= total || float64(free)/float64(total) >= float64(DiskLowPercent)/100 {
		return Condition{}, false
	}
	percent := int(math.Floor(float64(free) / float64(total) * 100))
	where := label
	if where == "" || where == path {
		where = path
	} else if path != "" {
		where = fmt.Sprintf("%s (%s)", label, path)
	}
	return condition("disk_low", path, LevelError, "Disken er næsten fuld",
		fmt.Sprintf("%s har kun %d %% plads tilbage. Slet noget, du ikke behøver, eller flyt data til en større disk.", where, percent),
		"/system/server"), true
}

// BackupCondition reports that the newest verified backup is missing or older
// than 26 hours.
func BackupCondition(lastVerified *time.Time, now time.Time) (Condition, bool) {
	if lastVerified != nil && now.Sub(*lastVerified) <= BackupMaxAge {
		return Condition{}, false
	}
	detail := "Der er ingen gennemført backup endnu. Gå til System → Backup, og tag en backup. Kontrollér også, at den daglige backup kører."
	if lastVerified != nil {
		detail = "Den nyeste backup er mere end 26 timer gammel. Gå til System → Backup, og tag en ny backup. Kontrollér også, at den daglige backup kører."
	}
	return condition("backup_overdue", "backup", LevelError, "Backup er for gammel", detail, "/system/backup"), true
}

// BackupKeyCondition reports that backups were made before, but the server now
// has no key and makes none.
func BackupKeyCondition() Condition {
	return condition("backup_key_missing", "backup-key", LevelError, "Der bliver ikke taget backup",
		"Serveren mangler sin backup-nøgle, så nye backups er slået fra. Læg den gamle nøglefil (backup-encryption.key) tilbage, og genstart Media Manager. Uden den kan dine tidligere backups heller ikke åbnes.",
		"/system/backup")
}

// IndexerCondition reports an enabled indexer that has been failing for at
// least an hour.
func IndexerCondition(id, name string, failingSince, now time.Time) (Condition, bool) {
	if failingSince.IsZero() || now.Sub(failingSince) < IndexerFailingFor {
		return Condition{}, false
	}
	return condition("indexer_failing", id, LevelError, "En indexer virker ikke",
		fmt.Sprintf("Indexeren %s har fejlet i mere end en time. Åbn Kilder, kontrollér adressen og nøglen, og prøv igen.", name),
		"/kilder"), true
}

// AltMountCondition reports an enabled AltMount connection that did not answer.
func AltMountCondition(id, name string) Condition {
	return condition("altmount_unreachable", id, LevelError, "AltMount svarer ikke",
		fmt.Sprintf("Media Manager kan ikke få kontakt til %s. Kontrollér, at AltMount kører, og at adressen og nøglen under Indstillinger → Forbindelser er rigtige.", name),
		"/system/altmount")
}

// CatalogCondition reports that the latest nightly catalog refresh failed.
func CatalogCondition(profile string) Condition {
	label := profile
	switch profile {
	case "main":
		label = "hovedkatalogerne"
	case "kids":
		label = "børnekatalogerne"
	}
	return condition("catalog_refresh_failed", profile, LevelWarning, "Katalogopdateringen fejlede",
		fmt.Sprintf("Det seneste natteløb for %s fejlede. Åbn Kataloger, se loggen, og prøv at bygge katalogerne igen.", label),
		"/kataloger")
}

// CertificateCondition reports a readable TLS certificate expiring within 10
// days (or already expired).
func CertificateCondition(path string, notAfter, now time.Time) (Condition, bool) {
	if notAfter.IsZero() || notAfter.After(now.Add(CertificateExpiringIn)) {
		return Condition{}, false
	}
	date := notAfter.UTC().Format("02-01-2006")
	if !notAfter.After(now) {
		return condition("certificate_expiring", path, LevelError, "Certifikatet er udløbet",
			fmt.Sprintf("TLS-certifikatet i %s er udløbet (%s). Forny certifikatet i Cosmos eller hos den, der udsteder det.", path, date),
			"/system"), true
	}
	days := int(math.Ceil(notAfter.Sub(now).Hours() / 24))
	if days < 1 {
		days = 1
	}
	return condition("certificate_expiring", path, LevelWarning, "Certifikatet udløber snart",
		fmt.Sprintf("TLS-certifikatet i %s udløber om %d dage (%s). Forny certifikatet i Cosmos eller hos den, der udsteder det.", path, days, date),
		"/system"), true
}

// CertificateExpiry reads the expiry time of the leaf certificate in a PEM (or
// DER) file. ok is false when the file cannot be read or holds no certificate.
func CertificateExpiry(read func(string) ([]byte, error), path string) (time.Time, bool) {
	raw, err := read(path)
	if err != nil {
		return time.Time{}, false
	}
	for {
		block, rest := pem.Decode(raw)
		if block == nil {
			break
		}
		if block.Type == "CERTIFICATE" {
			cert, err := x509.ParseCertificate(block.Bytes)
			if err == nil {
				return cert.NotAfter, true
			}
		}
		raw = rest
	}
	cert, err := x509.ParseCertificate(raw)
	if err != nil {
		return time.Time{}, false
	}
	return cert.NotAfter, true
}

// catalogLogAge is how long a failed build is worth telling about. Catalogs in
// use are tried every night.
const catalogLogAge = 48 * time.Hour

// catalogAttempt is when the newest refresh in a catalog refresh log began.
func catalogAttempt(logLines []string) time.Time {
	var latest time.Time
	for _, line := range logLines {
		if fields := strings.Fields(line); len(fields) == 4 && fields[0] == "==" && fields[2] == "refresh" {
			if at, err := time.Parse(time.RFC3339, fields[1]); err == nil {
				latest = at
			}
		}
	}
	return latest
}

// CatalogOutcome reads the outcome of the newest refresh in a catalog refresh
// log. It returns "failed" when the latest attempt failed, "unknown" when no
// attempt is present, or the recorded outcome otherwise.
func CatalogOutcome(logLines []string) string {
	outcome := "unknown"
	attempt := ""
	for _, line := range logLines {
		line = strings.TrimSpace(line)
		fields := strings.Fields(line)
		if len(fields) == 4 && fields[0] == "==" && fields[1] != "" && fields[2] == "refresh" {
			attempt = fields[1]
			outcome = "unknown"
			continue
		}
		if attempt == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "installed "), strings.HasPrefix(line, "installerede "):
			outcome = "installed"
		case line == "unchanged", line == "uændret":
			outcome = "unchanged"
		case strings.HasPrefix(line, "new snapshot lost too much"), strings.HasPrefix(line, "den nye udgave mistede for meget"):
			outcome = "held"
		case strings.HasPrefix(line, "catalog build failed:"), strings.HasPrefix(line, "katalogbyggeriet fejlede:"), strings.HasPrefix(line, "kataloggeneratoren fejlede:"),
			strings.Contains(line, "keeping the current"), strings.Contains(line, "beholder den nuværende"):
			outcome = "failed"
		}
	}
	return outcome
}

// StreamLimitRefusal is one viewer's refusal count in the last 24 hours.
type StreamLimitRefusal struct {
	Viewer string
	Count  int
}

// StreamLimitRefusalWindow is how far back refusals are counted.
const StreamLimitRefusalWindow = 24 * time.Hour

// StreamLimitCondition reports that a viewer request was refused by the
// per-viewer concurrent stream limit, with the number of refusals in the last
// 24 hours and who hit the limit.
func StreamLimitCondition(refusals []StreamLimitRefusal) (Condition, bool) {
	total := 0
	names := []string{}
	for _, item := range refusals {
		if item.Viewer == "" || item.Count <= 0 {
			continue
		}
		total += item.Count
		names = append(names, item.Viewer)
	}
	if total == 0 {
		return Condition{}, false
	}
	countText := fmt.Sprintf("%d afspilninger", total)
	if total == 1 {
		countText = "1 afspilning"
	}
	who := strings.Join(names, ", ")
	if len(names) > 1 {
		who = strings.Join(names[:len(names)-1], ", ") + " og " + names[len(names)-1]
	}
	return condition("stream_limit_reached", "limit", LevelWarning,
		"Grænsen for samtidige afspilninger blev nået",
		fmt.Sprintf("Der blev afvist %s i de sidste 24 timer, fordi grænsen for samtidige afspilninger blev nået (%s). Gå til Indstillinger → Stremio og Nuvio for at ændre grænsen.", countText, who),
		"/indstillinger/stremio"), true
}
