package api

import (
	"archive/zip"
	"bytes"
	"net/http"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// addCert 收下使用者自己的憑證，回傳編號。存網域的時候才真的用。
func (s *Server) addCert(w http.ResponseWriter, r *http.Request) error {
	var b struct{ Cert, Key string }
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	got, err := s.Engine.AddCert([]byte(b.Cert), []byte(b.Key))
	if err != nil {
		if why, known := err.(*lang.Text); known {
			return config.Problems{config.NewProblem("", "options.cert", why)}
		}
		return err
	}
	reply.JSON(w, http.StatusOK, got)
	return nil
}

type issueBody struct {
	Names    []string
	Lifetime string
}

// issueCert 簽一張給別的程式用的，包成 zip。私鑰只給這一次，這裡不留。
func (s *Server) issueCert(w http.ResponseWriter, r *http.Request) error {
	var b issueBody
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	got, names, err := s.Engine.IssueFor(r.Context(), b.Names, b.Lifetime)
	if err != nil {
		return err
	}
	root, err := s.Engine.RootCert()
	if err != nil {
		return err
	}
	name := strings.NewReplacer("*", "_", ":", "-").Replace(names[0])
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, f := range []struct {
		name string
		body []byte
	}{{name + ".crt", got.Cert}, {name + ".key", got.Key}, {"devdomain-root.crt", root}} {
		into, err := z.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: got.NotBefore})
		if err == nil {
			_, err = into.Write(f.body)
		}
		if err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	s.Engine.Note(r.Context(), events.Event{Kind: events.Settings, Say: lang.T("簽發憑證：{names}", lang.Join(names))})
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="`+name+`.zip"`)
	h.Set("Cache-Control", "no-store")
	w.Write(out.Bytes()) // 對方已經斷線的話，寫不進去也沒關係
	return nil
}
