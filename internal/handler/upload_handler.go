package handler

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gin-gonic/gin"
)

type UploadHandler struct{}

func NewUploadHandler() *UploadHandler {
	return &UploadHandler{}
}

// UploadFile menangani POST /api/upload
func (h *UploadHandler) UploadFile(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "File wajib diunggah (multipart 'file')."})
		return
	}

	uploadDir := "./uploads"
	_ = os.MkdirAll(uploadDir, 0755)

	ext := filepath.Ext(file.Filename)
	uniqueFilename := fmt.Sprintf("upload_%d%s", time.Now().UnixNano(), ext)
	targetPath := filepath.Join(uploadDir, uniqueFilename)

	if err := c.SaveUploadedFile(file, targetPath); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Gagal menyimpan file: " + err.Error()})
		return
	}

	fileURL := fmt.Sprintf("/uploads/%s", uniqueFilename)

	c.JSON(http.StatusOK, gin.H{
		"success":  true,
		"message":  "File berhasil diunggah.",
		"file_url": fileURL,
		"filename": file.Filename,
		"size":     file.Size,
	})
}
