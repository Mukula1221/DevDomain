package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/edge"
	"devdomain/internal/edge/mailbox"
	"devdomain/internal/engine"
	"devdomain/internal/term"
	"devdomain/lang"
)

var mailUsage = lang.T("mail [show <編號> [--raw]|rm <編號|--all>|on|off]")

func (a *App) mail(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return a.mails(ctx)
	}
	act, ok := map[string]func(context.Context, []string) error{
		"show": a.showMail, "rm": a.removeMail, "delete": a.removeMail,
		"list": func(ctx context.Context, _ []string) error { return a.mails(ctx) },
		"on":   func(ctx context.Context, _ []string) error { return a.receive(ctx, true) },
		"off":  func(ctx context.Context, _ []string) error { return a.receive(ctx, false) },
	}[args[0]]
	if !ok {
		return term.Usage(nil)
	}
	return act(ctx, args[1:])
}

// askMail 問收信的那一邊。
func (a *App) askMail(ctx context.Context, method, action string, into any) error {
	client := a.Engine.Edge(a.settingsOrDefault())
	if client == nil {
		return engine.ErrNoMail
	}
	return client.In(a.Lang).Call(ctx, method, action, nil, into)
}

// cell 是信裡的文字，要放在一行裡面。
func cell(s string) string { return strings.Join(strings.Fields(term.Clean(s)), " ") }

func (a *App) mails(ctx context.Context) error {
	var list edge.MailList
	if err := a.askMail(ctx, http.MethodGet, "mail", &list); err != nil {
		return err
	}
	now, err := a.edgeState(ctx)
	if err != nil {
		return err
	}
	s := a.settingsOrDefault()
	if len(list.Letters) > 0 {
		rows := [][]string{{a.t("編號"), a.t("時間"), a.t("寄件人"), a.t("收件人"), a.t("標題")}}
		for _, l := range list.Letters {
			mark := "  "
			if !l.Read {
				mark = "● "
			}
			rows = append(rows, []string{mark + strconv.Itoa(l.ID), l.At.Local().Format("01/02 15:04"), cell(l.From), cell(strings.Join(l.To, " ")), cell(l.Subject)})
		}
		term.Headed(a.Out, term.Bold, rows)
		if list.More {
			a.say("僅列出最新的{n}封，共{total}封。", len(list.Letters), list.Total)
		}
		a.say("")
	}
	switch m := now.Mail; {
	case m.Why != "":
		fmt.Fprintln(a.Out, m.Why)
	case m.State != edge.Listening:
		a.say("收信功能未啟用。執行 devdomain mail on 啟用後，會攔截程式寄出的信件，不會實際寄出。")
	case len(list.Letters) == 0:
		a.say("尚無信件。請將程式的寄信主機設為 localhost，port 設為{port}。", s.MailPort)
	}
	return nil
}

func mailID(args []string) (int, error) {
	if len(args) > 0 {
		if id, err := strconv.Atoi(args[0]); err == nil && id > 0 {
			return id, nil
		}
	}
	return 0, term.Usage(lang.T("請指定編號，例如 12。"))
}

func (a *App) showMail(ctx context.Context, args []string) error {
	raw := slices.Contains(args, "--raw")
	id, err := mailID(slices.DeleteFunc(slices.Clone(args), func(x string) bool { return x == "--raw" }))
	if err != nil {
		return err
	}
	action := "mail/" + strconv.Itoa(id)
	var m edge.MailDetail
	if err := a.askMail(ctx, http.MethodGet, action, &m); err != nil {
		return err
	}
	if raw {
		if err := a.copyMail(ctx, action+"/raw"); err != nil {
			return err
		}
	} else {
		a.printMail(m)
	}
	return a.askMail(ctx, http.MethodPost, action+"/read", nil)
}

// copyMail 照原樣印出來，才能導到檔案。
func (a *App) copyMail(ctx context.Context, action string) error {
	res, err := a.Engine.Edge(a.settingsOrDefault()).In(a.Lang).Open(ctx, http.MethodGet, action, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK { // 剛剛還在，中間被刪掉
		return mailbox.ErrGone
	}
	_, err = io.Copy(a.Out, res.Body)
	return err
}

func (a *App) printMail(m edge.MailDetail) {
	paint := term.Painter(a.Out)
	fmt.Fprintln(a.Out, paint(term.Bold, cell(m.Subject)))
	rows := [][]string{{a.t("寄件人"), cell(m.From)}, {a.t("收件人"), cell(strings.Join(m.To, " "))}, {a.t("時間"), m.At.Local().Format("2006/01/02 15:04:05")}}
	for _, p := range m.Parts {
		if !p.Inline {
			rows = append(rows, []string{a.t("附件"), cell(p.Name) + "  " + term.Size(p.Size)})
		}
	}
	term.Table(a.Out, rows, func(_, col int, s string) string {
		if col == 0 {
			return paint(term.Gray, s)
		}
		return s
	})
	a.say("")
	switch {
	case m.Text.Charset != "":
		a.say("無法顯示{charset}編碼的內容。使用 --raw 檢視原始內容。", m.Text.Charset)
	case m.Converted:
		fmt.Fprintln(a.Out, paint(term.Gray, a.t("這封信只有網頁格式，以下為轉換後的文字。")))
	}
	fmt.Fprintln(a.Out, strings.TrimRight(term.Clean(m.Text.Text), "\r\n"))
}

func (a *App) removeMail(ctx context.Context, args []string) error {
	yes := slices.Contains(args, "--yes") || slices.Contains(args, "-y")
	if !slices.Contains(args, "--all") {
		id, err := mailID(args)
		if err != nil {
			return err
		}
		if err := a.askMail(ctx, http.MethodDelete, "mail/"+strconv.Itoa(id), nil); err != nil {
			return err
		}
		a.say("已刪除第{id}封。", id)
		return nil
	}
	if !yes && !term.Confirm(a.In, a.Out, a.t("要刪除全部信件嗎？刪除後無法復原。")) {
		return lang.T("未刪除")
	}
	if err := a.Engine.ClearMail(ctx); err != nil {
		return err
	}
	a.say("已刪除全部信件。")
	return nil
}

func (a *App) receive(ctx context.Context, on bool) error {
	if err := a.Engine.SetMail(ctx, on); err != nil {
		return err
	}
	if !on {
		a.say("已停止收信，已收到的信件會保留。")
		return nil
	}
	port := a.settingsOrDefault().MailPort
	a.say("已開始收信。請將程式的寄信主機設為 localhost，port 設為{port}。", port)
	if a.Engine.HostToken == "" {
		a.say("建立 container 時請加上 -p {ports}，才能從這台電腦連線。", fmt.Sprintf("127.0.0.1:%d:%d", port, port))
	}
	now, err := a.edgeState(ctx)
	a.notYet(err, now.Mail.Why)
	return nil
}
