package httpapi

import (
	"net/http"
	"unicode/utf8"

	"github.com/soulteary/gorge-mailer/internal/mailer"

	"github.com/labstack/echo/v4"
)

type Deps struct {
	Dispatcher *mailer.Dispatcher
	Token      string
	BodyLimit  int
}

type apiResponse struct {
	Data  any       `json:"data,omitempty"`
	Error *apiError `json:"error,omitempty"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func RegisterRoutes(e *echo.Echo, deps *Deps) {
	e.GET("/", healthPing())
	e.GET("/healthz", healthPing())

	g := e.Group("/api/mailer")
	g.Use(tokenAuth(deps))

	g.POST("/send", send(deps))
	g.GET("/mailers", listMailers(deps))
}

func tokenAuth(deps *Deps) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if deps.Token == "" {
				return next(c)
			}
			token := c.Request().Header.Get("X-Service-Token")
			if token == "" {
				token = c.QueryParam("token")
			}
			if token == "" || token != deps.Token {
				return c.JSON(http.StatusUnauthorized, &apiResponse{
					Error: &apiError{Code: "ERR_UNAUTHORIZED", Message: "missing or invalid service token"},
				})
			}
			return next(c)
		}
	}
}

func healthPing() echo.HandlerFunc {
	return func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}
}

func respondOK(c echo.Context, data any) error {
	return c.JSON(http.StatusOK, &apiResponse{Data: data})
}

func respondErr(c echo.Context, status int, code, msg string) error {
	return c.JSON(status, &apiResponse{
		Error: &apiError{Code: code, Message: msg},
	})
}

type sendRequest struct {
	Message    mailer.EmailMessage `json:"message"`
	MailerKeys []string            `json:"mailerKeys,omitempty"`
}

func send(deps *Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req sendRequest
		if err := c.Bind(&req); err != nil {
			return respondErr(c, http.StatusBadRequest, "ERR_BAD_REQUEST", err.Error())
		}

		msg := &req.Message

		if msg.From.Address == "" {
			return respondErr(c, http.StatusBadRequest, "ERR_BAD_REQUEST", "from address is required")
		}
		if len(msg.To) == 0 {
			return respondErr(c, http.StatusBadRequest, "ERR_BAD_REQUEST", "at least one recipient is required")
		}
		if msg.Subject == "" {
			return respondErr(c, http.StatusBadRequest, "ERR_BAD_REQUEST", "subject is required")
		}

		if deps.BodyLimit > 0 {
			msg.TextBody = truncateUTF8(msg.TextBody, deps.BodyLimit)
			msg.HTMLBody = truncateUTF8(msg.HTMLBody, deps.BodyLimit)
		}

		result, err := deps.Dispatcher.SendWith(msg, req.MailerKeys)
		if err != nil {
			if _, ok := err.(*mailer.PermanentError); ok {
				return respondErr(c, http.StatusUnprocessableEntity, "ERR_PERMANENT_FAILURE", err.Error())
			}
			return respondErr(c, http.StatusBadGateway, "ERR_SEND_FAILED", err.Error())
		}

		return respondOK(c, result)
	}
}

func listMailers(deps *Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		return respondOK(c, deps.Dispatcher.MailerInfo())
	}
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	for maxBytes > 0 && !utf8.RuneStart(s[maxBytes]) {
		maxBytes--
	}
	return s[:maxBytes]
}
