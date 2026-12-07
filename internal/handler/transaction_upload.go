package handler

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

// maxSignatureBytes adalah batas ukuran berkas tanda tangan (5 MB).
const maxSignatureBytes = 5 << 20

// maxPhotoBytes adalah batas ukuran berkas foto (10 MB).
const maxPhotoBytes = 10 << 20

// allowedImageExtensions memetakan MIME yang diizinkan ke ekstensi berkas.
var allowedImageExtensions = map[string]string{
	"image/jpeg": "jpg",
	"image/jpg":  "jpg",
	"image/png":  "png",
	"image/webp": "webp",
}

// validateImageUpload memeriksa ukuran dan jenis berkas gambar.
func validateImageUpload(c *gin.Context, maxBytes int64) (string, bool) {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Berkas wajib diunggah pada field 'file'."})
		return "", false
	}
	if fileHeader.Size > maxBytes {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": fmt.Sprintf("Ukuran berkas maksimal %d MB.", maxBytes/(1<<20)),
		})
		return "", false
	}

	contentType := strings.ToLower(strings.TrimSpace(fileHeader.Header.Get("Content-Type")))
	ext, ok := allowedImageExtensions[contentType]
	if !ok {
		// Sebagian klien tidak mengirim Content-Type; simpulkan dari ekstensi nama berkas.
		switch strings.ToLower(filepath.Ext(fileHeader.Filename)) {
		case ".jpg", ".jpeg":
			ext, ok = "jpg", true
		case ".png":
			ext, ok = "png", true
		case ".webp":
			ext, ok = "webp", true
		}
	}
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Format berkas harus JPEG, PNG, atau WEBP.",
		})
		return "", false
	}
	return ext, true
}
