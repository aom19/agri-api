package middleware

import (
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
)

// Mesajele care înlocuiesc erorile tehnice în răspunsuri.
const (
	MsgUnexpected   = "A apărut o eroare neașteptată. Încearcă din nou; dacă se repetă, anunță administratorul."
	MsgDuplicate    = "Există deja o înregistrare cu aceleași date."
	MsgInvalidData  = "Datele trimise nu sunt complete sau nu sunt valide."
	MsgMissingRef   = "Una dintre înregistrările alese nu mai există. Reîncarcă pagina și încearcă din nou."
	MsgInUse        = "Înregistrarea este folosită în altă parte și nu poate fi ștearsă sau modificată."
	MsgNotFound     = "Înregistrarea nu a fost găsită."
	MsgUnavailable  = "Serverul nu poate ajunge acum la baza de date. Încearcă din nou peste câteva momente."
	maxErrorBodyLen = 64 << 10
)

// uniqueMessages: mesajul pentru fiecare constrângere de unicitate cunoscută.
var uniqueMessages = map[string]string{
	"idx_fields_cadastral_number_unique":      "Există deja un teren cu acest număr cadastral.",
	"machines_code_unique_idx":                "Există deja un utilaj cu acest cod.",
	"machines_registration_number_unique_idx": "Există deja un utilaj cu acest număr de înmatriculare.",
	"implements_code_unique_idx":              "Există deja un echipament agricol cu acest cod.",
	"user_profiles_phone_key_unique":          "Telefonul este deja folosit de alt cont.",
	"users_email_key":                         "Există deja un cont cu această adresă de e-mail.",
	"idx_resources_name_unique":               "Există deja o resursă cu acest nume.",
	"users_email_lower_unique":                "Există deja un cont cu această adresă de e-mail.",
	"idx_roles_code_unique":                   "Există deja un rol cu acest cod.",
	"operation_packages_name_unique":          "Există deja un pachet de lucrări cu acest nume.",
	"field_crops_one_open_per_field":          "Terenul are deja o cultură în desfășurare.",
}

var constraintName = regexp.MustCompile(`constraint "([^"]+)"`)

// friendlyError întoarce mesajul și codul HTTP pentru un mesaj tehnic (Postgres, database/sql,
// conexiune, JSON); ok=false când mesajul e deja pentru oameni și rămâne cum e.
func friendlyError(message string) (string, int, bool) {
	switch {
	case strings.Contains(message, "pq: "):
		return friendlyPostgres(message)
	case strings.Contains(message, "sql: no rows"):
		return MsgNotFound, http.StatusNotFound, true
	case strings.Contains(message, "sql: "),
		strings.Contains(message, "driver: bad connection"):
		return MsgUnexpected, http.StatusInternalServerError, true
	case strings.Contains(message, "dial tcp"),
		strings.Contains(message, "connection refused"),
		strings.Contains(message, "context deadline exceeded"):
		return MsgUnavailable, http.StatusServiceUnavailable, true
	case strings.HasPrefix(message, "json: "),
		strings.HasPrefix(message, "invalid character"),
		strings.HasPrefix(message, "unexpected EOF"),
		message == "EOF",
		strings.HasPrefix(message, "parsing time"),
		strings.HasPrefix(message, "strconv."),
		strings.Contains(message, "Error:Field validation for"):
		return MsgInvalidData, http.StatusBadRequest, true
	}
	return "", 0, false
}

func friendlyPostgres(message string) (string, int, bool) {
	switch {
	case strings.Contains(message, "duplicate key value"):
		if m := constraintName.FindStringSubmatch(message); m != nil {
			if text, ok := uniqueMessages[m[1]]; ok {
				return text, http.StatusConflict, true
			}
		}
		return MsgDuplicate, http.StatusConflict, true
	case strings.Contains(message, "violates foreign key constraint"):
		// „update or delete on table” = rândul e folosit de altul; „insert or update” = lipsește cel ales
		if strings.Contains(message, "update or delete on table") {
			return MsgInUse, http.StatusConflict, true
		}
		return MsgMissingRef, http.StatusUnprocessableEntity, true
	case strings.Contains(message, "invalid input syntax"),
		strings.Contains(message, "invalid input value"),
		strings.Contains(message, "violates check constraint"),
		strings.Contains(message, "violates not-null constraint"),
		strings.Contains(message, "value too long"),
		strings.Contains(message, "out of range"):
		return MsgInvalidData, http.StatusBadRequest, true
	}
	return MsgUnexpected, http.StatusInternalServerError, true
}

// safeErrorWriter ține deoparte corpul răspunsurilor JSON de eroare, ca să poată fi curățat.
type safeErrorWriter struct {
	gin.ResponseWriter
	buf      bytes.Buffer
	buffered bool
}

func (w *safeErrorWriter) capture() bool {
	if w.buffered {
		return true
	}
	if w.ResponseWriter.Status() < http.StatusBadRequest || w.ResponseWriter.Written() {
		return false
	}
	if !strings.Contains(w.Header().Get("Content-Type"), "application/json") {
		return false
	}
	w.buffered = true
	return true
}

func (w *safeErrorWriter) Write(data []byte) (int, error) {
	if w.capture() {
		return w.buf.Write(data)
	}
	return w.ResponseWriter.Write(data)
}

func (w *safeErrorWriter) WriteString(s string) (int, error) {
	if w.capture() {
		return w.buf.WriteString(s)
	}
	return w.ResponseWriter.WriteString(s)
}

// SafeErrors nu lasă erorile tehnice (Postgres, SQL, decodarea JSON) să ajungă la utilizator:
// un răspuns de eroare al cărui mesaj e tehnic primește un mesaj clar, în română, și codul
// potrivit (409 pentru duplicate etc.); mesajul original se scrie în log. Celelalte răspunsuri
// trec neatinse.
func SafeErrors(logError func(method, path, original string)) gin.HandlerFunc {
	return func(c *gin.Context) {
		writer := &safeErrorWriter{ResponseWriter: c.Writer}
		c.Writer = writer
		c.Next()
		c.Writer = writer.ResponseWriter
		if !writer.buffered {
			return
		}

		status := writer.ResponseWriter.Status()
		body := writer.buf.Bytes()
		if friendly, code, original, ok := sanitizeErrorBody(body); ok {
			if logError != nil {
				logError(c.Request.Method, hideToken(c.Request.URL.Path), original)
			}
			body, _ = json.Marshal(gin.H{"error": friendly})
			status = code
		}
		writer.ResponseWriter.WriteHeader(status)
		_, _ = writer.ResponseWriter.Write(body)
	}
}

// sanitizeErrorBody citește {"error": "..."} sau {"errors": {...}}; dacă vreun mesaj e tehnic,
// întoarce mesajul clar care îl înlocuiește, codul HTTP și mesajul original.
func sanitizeErrorBody(body []byte) (string, int, string, bool) {
	if len(body) == 0 || len(body) > maxErrorBodyLen {
		return "", 0, "", false
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", 0, "", false
	}
	var messages []string
	var single string
	if raw, ok := payload["error"]; ok && json.Unmarshal(raw, &single) == nil {
		messages = append(messages, single)
	}
	var many map[string]string
	if raw, ok := payload["errors"]; ok && json.Unmarshal(raw, &many) == nil {
		for _, message := range many {
			messages = append(messages, message)
		}
	}
	for _, message := range messages {
		if friendly, code, ok := friendlyError(message); ok {
			return friendly, code, message, true
		}
	}
	return "", 0, "", false
}
