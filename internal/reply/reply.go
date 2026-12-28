// Package reply 是 API 回應的格式。管理程式和 devdomain-host 用同一種，網頁才不用分兩種處理。
package reply

import (
	"encoding/json"
	"errors"
	"net/http"

	"devdomain/internal/config"
)

// Error 是送給網頁和指令的錯誤。Problems 有值時，代表某些欄位要修改。
// Project 有值時，代表到那個專案的設定改了就會好。Message 只說發生什麼事，不寫要按哪裡：
// 網頁、指令、通知和 AI 工具的做法不一樣，各自看 Code 說明。
type Error struct {
	Code     string          `json:"code"`
	Message  string          `json:"message"`
	Problems config.Problems `json:"problems,omitempty"`
	Project  string          `json:"project,omitempty"`
}

func (e *Error) Error() string { return e.Message }

// Status 是帶有 HTTP 狀態碼的錯誤。
type Status struct {
	Code    int
	Message string
}

func (e *Status) Error() string { return e.Message }

// Because 回報一個帶狀態碼的錯誤。
func Because(code int, message string) error { return &Status{Code: code, Message: message} }

func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v) // 對方已經斷線的話，寫不進去也沒關係
}

// Fail 把常見的錯誤換成對應的狀態碼。known 是 false 時，代表是沒有特別處理的錯誤。
func Fail(err error) (status int, body Error, known bool) {
	var problems config.Problems
	var coded *Status
	var tooBig *http.MaxBytesError
	var told *Error
	switch {
	case errors.As(err, &problems):
		return http.StatusUnprocessableEntity, Error{Code: "invalid", Message: "有欄位要修改", Problems: problems}, true
	case errors.As(err, &told):
		body = *told
		body.Message = err.Error() // 可能跟別的原因放在一起
		return http.StatusConflict, body, true
	case errors.As(err, &tooBig):
		return http.StatusRequestEntityTooLarge, Error{Code: "too-big", Message: "內容太大了"}, true
	case errors.As(err, &coded):
		return coded.Code, Error{Code: "failed", Message: err.Error()}, true
	}
	return http.StatusInternalServerError, Error{Code: "failed", Message: err.Error()}, false
}

// Read 讀請求裡的 JSON。
func Read(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return err
		}
		return Because(http.StatusBadRequest, "送來的內容讀不懂："+err.Error())
	}
	return nil
}
