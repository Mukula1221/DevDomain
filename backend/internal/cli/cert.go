package cli

import (
	"context"

	"devdomain/internal/engine"
	"devdomain/internal/events"
	"devdomain/internal/term"
	"devdomain/lang"
)

var certUsage = lang.T("cert [--info|new <名稱...> [--for 365d]|use <網域> [off]]")

// newCert 印出簽好的憑證和私鑰。用 PEM 印在一起，存成一個檔案就能用。
func (a *App) newCert(ctx context.Context, args []string) error {
	lifetime := ""
	names, err := flags(args, map[string]*string{"--for": &lifetime}, nil)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return term.Usage(lang.T("請指定名稱。"))
	}
	got, names, err := a.Engine.IssueFor(ctx, names, lifetime)
	if err != nil {
		return err
	}
	a.Engine.Note(ctx, events.Event{Kind: events.Settings, Say: lang.T("簽發憑證：{names}", lang.Join(names))})
	_, err = a.Out.Write(append(got.Cert, got.Key...))
	return err
}

// useCert 讓網域用自己的憑證，內容從標準輸入讀。
func (a *App) useCert(ctx context.Context, args []string) error {
	if len(args) == 0 || len(args) > 2 || (len(args) == 2 && args[1] != "off") {
		return term.Usage(nil)
	}
	s, err := a.find(args[0])
	if err != nil {
		return err
	}
	if len(args) == 2 {
		s.Options.Cert = ""
		if _, err := a.Engine.SaveSite(ctx, engine.SiteInput{Site: s}); err != nil {
			return err
		}
		a.say("{title}已改用 DevDomain 簽發的憑證。", s.Title())
		return nil
	}
	text, err := a.stdin()
	if err != nil {
		return err
	}
	got, err := a.Engine.AddCert([]byte(text), nil)
	if err != nil {
		return err
	}
	s.Options.Cert = got.ID
	if _, err := a.Engine.SaveSite(ctx, engine.SiteInput{Site: s}); err != nil {
		return err
	}
	a.say("{title}已改用自訂憑證，{date}到期。", s.Title(), got.NotAfter.Local().Format("2006/01/02"))
	return nil
}
