// Package response defines the unified JSON envelope and business error codes.
package response

// Business error codes. HTTP status stays 200 for business failures so the
// client only needs to inspect the code field.
const (
	CodeOK             = 0
	CodeBadRequest     = 400
	CodeUnauthorized   = 401
	CodeForbidden      = 403
	CodeNotFound       = 404
	CodeRateLimited    = 429
	CodeInternal       = 500
	CodeStockEmpty     = 1001
	CodeDuplicateBuy   = 1002
	CodeActivityClosed = 1003
	CodeDuplicateReq   = 1004
)

var messages = map[int]string{
	CodeOK:             "ok",
	CodeBadRequest:     "请求参数错误",
	CodeUnauthorized:   "未登录或登录已过期",
	CodeForbidden:      "无权访问",
	CodeNotFound:       "资源不存在",
	CodeRateLimited:    "请求过于频繁，请稍后再试",
	CodeInternal:       "服务内部错误",
	CodeStockEmpty:     "库存不足",
	CodeDuplicateBuy:   "每人限购一次",
	CodeActivityClosed: "活动未开始或已结束",
	CodeDuplicateReq:   "重复请求，请稍后查询订单",
}

// Response is the JSON envelope returned by every API endpoint.
type Response struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func OK(data any) Response {
	return Response{Code: CodeOK, Message: messages[CodeOK], Data: data}
}

func OKWithMessage(data any, msg string) Response {
	return Response{Code: CodeOK, Message: msg, Data: data}
}

func Fail(code int) Response {
	msg, ok := messages[code]
	if !ok {
		msg = "未知错误"
	}
	return Response{Code: code, Message: msg}
}

func FailWithMessage(code int, msg string) Response {
	return Response{Code: code, Message: msg}
}
