package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func (h *RecipientSigningHandler) Page(c *gin.Context) {
	h.setSecurityHeaders(c)
	page, err := recipientSigningTemplateFS.ReadFile("templates/recipient_signing.html")
	if err != nil {
		_ = c.Error(err)
		c.String(http.StatusInternalServerError, "Halaman tanda tangan belum dapat dimuat.")
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", page)
}

func (h *RecipientSigningHandler) Script(c *gin.Context) {
	h.setSecurityHeaders(c)
	script, err := recipientSigningTemplateFS.ReadFile("templates/recipient_signing.js")
	if err != nil {
		_ = c.Error(err)
		c.String(http.StatusInternalServerError, "Skrip tanda tangan belum dapat dimuat.")
		return
	}
	c.Data(http.StatusOK, "application/javascript; charset=utf-8", script)
}
