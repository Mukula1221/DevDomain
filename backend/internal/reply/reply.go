// Package reply 是 API 回應的格式。管理程式和 devdomain-host 用同一種，網頁才不用分兩種處理。
package reply

import (
	"encoding/json"
	"errors"
	"net/http"
	"syscall"

	"devdomain/internal/config"
	"devdomain/lang"
)

// Error 是送給網頁和指令的錯誤。Problems 有值時，代表某些欄位要修改。
// Project 有值時，代表到那個專案的設定改了就會好。Message 只說發生什麼事，不寫要按哪裡：
// 網頁、指令、通知和 AI 工具的做法不一樣，各自看 Code 說明。
type Error struct {
	Code     string          `json:"code"`
	Message  string          `json:"message"`
	Problems config.Problems `json:"problems,omitempty"`
	Project  string          `json:"project,omitempty"`
	Command  string          `json:"command,omitempty"` // 在終端機執行就會好的指令

	why error // Message 的原文，換語言用。從別的程式收到的沒有
}

// New 是有代碼的錯誤。project 是到哪個專案的設定改了就會好，沒有就留空白。
func New(code, project string, why error) *Error {
	return &Error{Code: code, Project: project, Message: why.Error(), why: why}
}

// With 換掉說明，其他的不變。
func (e Error) With(why error) Error {
	e.Message, e.why = why.Error(), why
	return e
}

// Said 是換成某一種語言的。
func (e Error) Said(c lang.Code) Error {
	if e.why != nil {
		e.Message = lang.Say(c, e.why)
	}
	e.Problems = e.Problems.Said(c)
	return e
}

func (e *Error) Error() string         { return e.Message }
func (e *Error) In(c lang.Code) string { return e.Said(c).Message }

// Status 是帶有 HTTP 狀態碼的錯誤。
type Status struct {
	Code int
	Why  error
}

func (e *Status) Error() string         { return e.Why.Error() }
func (e *Status) In(c lang.Code) string { return lang.Say(c, e.Why) }

// Because 回報一個帶狀態碼的錯誤。
func Because(code int, why error) error { return &Status{Code: code, Why: why} }

func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v) // 對方已經斷線的話，寫不進去也沒關係
}

// Fail 把常見的錯誤換成對應的狀態碼，送出去之前要用 Said 換成對方的語言。known 是 false 時，代表是沒有特別處理的錯誤。
func Fail(err error) (status int, body Error, known bool) {
	var problems config.Problems
	var coded *Status
	var tooBig *http.MaxBytesError
	var told *Error
	switch {
	case errors.As(err, &problems):
		return http.StatusUnprocessableEntity, Error{Code: "invalid", Problems: problems}.With(lang.T("有欄位需要修改")), true
	case errors.As(err, &told):
		return http.StatusConflict, told.With(err), true // 可能跟別的原因放在一起
	case errors.As(err, &tooBig):
		return http.StatusRequestEntityTooLarge, *New("too-big", "", lang.T("內容過大")), true
	case errors.As(err, &coded):
		return coded.Code, *New("failed", "", err), true
	case errors.Is(err, syscall.ENOSPC):
		return http.StatusInternalServerError, *New("failed", "", lang.T("磁碟空間不足")), false
	}
	return http.StatusInternalServerError, *New("failed", "", err), false
}

// Read 讀請求裡的 JSON。
func Read(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return err
		}
		return Because(http.StatusBadRequest, lang.T("無法解析請求內容：{why}", err))
	}
	return nil
}
