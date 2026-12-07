package handler

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"letsgo-backend-go/internal/config"
	"letsgo-backend-go/internal/httpx"
	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type AuthHandler struct {
	db  *gorm.DB
	cfg *config.Config
}

var (
	errOfficerProvisioningConflict  = errors.New("officer assignment changed during provisioning")
	errPendingPasswordResetConflict = errors.New("pending password reset target changed")
)

func NewAuthHandler(db *gorm.DB, cfg *config.Config) *AuthHandler {
	return &AuthHandler{db: db, cfg: cfg}
}

type LoginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.WriteError(c, http.StatusBadRequest, "invalid_request", "Username dan password wajib diisi.")
		return
	}

	var user model.User
	err := h.db.Preload("Role").Preload("Warehouse").
		Where("username = ? AND is_active = ?", req.Username, true).
		First(&user).Error
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			slog.Error("login account lookup failed", "request_id", c.GetString("request_id"))
			httpx.WriteError(c, http.StatusServiceUnavailable, "auth_unavailable", "Layanan login sementara tidak tersedia.")
			return
		}
		slog.Warn("login rejected", "request_id", c.GetString("request_id"), "reason", "invalid_credentials")
		httpx.WriteError(c, http.StatusUnauthorized, "invalid_credentials", "Username atau password salah.")
		return
	}

	if user.PasswordHash == nil || !utils.CheckPasswordHash(req.Password, *user.PasswordHash) {
		slog.Warn("login rejected", "request_id", c.GetString("request_id"), "reason", "invalid_credentials")
		httpx.WriteError(c, http.StatusUnauthorized, "invalid_credentials", "Username atau password salah.")
		return
	}

	roleKey := "lapangan"
	if user.Role != nil {
		roleKey = user.Role.RoleKey
	}

	// Deteksi manager_unit: setiap Manager yang ditugaskan ke Unit Layanan (PrimaryWarehouseID != nil)
	// adalah Manager Unit yang aksesnya dibatasi khusus unit tersebut (bukan Global UPKAL 2).
	managerUnit := false
	if strings.EqualFold(roleKey, "manager") && user.PrimaryWarehouseID != nil {
		managerUnit = true
		// Validasi sinkronisasi dengan penugasan warehouse_officers jika ada
		var officer model.WarehouseOfficer
		err := h.db.Where("user_id = ? AND is_active = ?", user.ID, true).First(&officer).Error
		if err == nil {
			if officer.WarehouseID != *user.PrimaryWarehouseID {
				// Sinkronkan primary warehouse user ke warehouse officer yang ditugaskan
				user.PrimaryWarehouseID = &officer.WarehouseID
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			slog.Error("login officer scope lookup failed", "request_id", c.GetString("request_id"))
			httpx.WriteError(c, http.StatusServiceUnavailable, "auth_unavailable", "Layanan login sementara tidak tersedia.")
			return
		}
	}

	var warehouseIDStr *string
	if user.PrimaryWarehouseID != nil {
		s := user.PrimaryWarehouseID.String()
		warehouseIDStr = &s
	}

	// Jika global role (admin atau manager non-unit), warehouse_id di token = nil
	isGlobal := strings.EqualFold(roleKey, "admin") ||
		(strings.EqualFold(roleKey, "manager") && !managerUnit) ||
		user.GlobalWarehouseAccess
	effectiveWarehouseID := warehouseIDStr
	if isGlobal {
		effectiveWarehouseID = nil
	}

	roles, err := h.effectiveRoles(user.ID, roleKey)
	if err != nil {
		slog.Error("login role lookup failed", "request_id", c.GetString("request_id"))
		httpx.WriteError(c, http.StatusServiceUnavailable, "auth_unavailable", "Hak akses akun sementara tidak dapat dimuat.")
		return
	}

	token, err := utils.GenerateJWT(
		user.ID.String(),
		user.Username,
		roleKey,
		roles,
		user.RoleID,
		effectiveWarehouseID,
		user.FullName,
		h.cfg.JWTSecret,
		managerUnit,
		user.GlobalWarehouseAccess,
		user.MustChangePassword,
	)

	if err != nil {
		slog.Error("login token creation failed", "request_id", c.GetString("request_id"))
		httpx.WriteInternalError(c)
		return
	}

	var warehouseData interface{} = nil
	if isGlobal {
		warehouseData = gin.H{
			"id":   nil,
			"code": "UP_KAL2",
			"name": "Konsolidasi Semua Unit UPKAL 2",
		}
	} else if user.Warehouse != nil {
		warehouseData = gin.H{
			"id":   user.Warehouse.ID.String(),
			"code": user.Warehouse.Code,
			"name": user.Warehouse.Name,
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success":              true,
		"message":              "Login berhasil",
		"token":                token,
		"must_change_password": user.MustChangePassword,
		"user": gin.H{
			"id":                      user.ID,
			"username":                user.Username,
			"full_name":               user.FullName,
			"role":                    roleKey,
			"roles":                   roles,
			"global_warehouse_access": user.GlobalWarehouseAccess,
			"role_name":               roleName(user.Role, roleKey),
			"primary_warehouse_id":    user.PrimaryWarehouseID,
			"warehouse":               warehouseData,
			"must_change_password":    user.MustChangePassword,
		},
	})
}

func (h *AuthHandler) GetMe(c *gin.Context) {
	val, exists := c.Get("user")
	if !exists {
		httpx.WriteError(c, http.StatusUnauthorized, "unauthorized", "Sesi tidak valid.")
		return
	}

	claims, ok := val.(*utils.JWTClaims)
	if !ok || claims == nil {
		httpx.WriteError(c, http.StatusUnauthorized, "unauthorized", "Sesi tidak valid.")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"user":    claims,
	})
}

// ChangePasswordRequest payload untuk POST /api/auth/change-password
type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password" binding:"required"`
	NewPassword     string `json:"new_password" binding:"required"`
}

// ChangePassword menangani POST /api/auth/change-password
func (h *AuthHandler) ChangePassword(c *gin.Context) {
	var req ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.WriteError(c, http.StatusBadRequest, "invalid_request", "Password saat ini dan password baru wajib diisi.")
		return
	}

	if len(req.NewPassword) < 3 {
		httpx.WriteFieldErrors(c, http.StatusBadRequest, "validation_failed", "Periksa kembali input.", []httpx.FieldError{
			{Field: "new_password", Code: "min_length", Message: "Password baru minimal 3 karakter."},
		})
		return
	}

	val, exists := c.Get("user")
	if !exists {
		httpx.WriteError(c, http.StatusUnauthorized, "unauthorized", "Sesi tidak valid.")
		return
	}
	claims := val.(*utils.JWTClaims)
	userUUID, err := uuid.Parse(claims.ID)
	if err != nil {
		httpx.WriteError(c, http.StatusUnauthorized, "unauthorized", "Sesi tidak valid.")
		return
	}

	var user model.User
	if err := h.db.Preload("Role").First(&user, "id = ? AND is_active = ?", userUUID, true).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			httpx.WriteError(c, http.StatusUnauthorized, "unauthorized", "Sesi tidak lagi berlaku.")
		} else {
			slog.Error("password change account lookup failed", "request_id", c.GetString("request_id"))
			httpx.WriteError(c, http.StatusServiceUnavailable, "auth_unavailable", "Layanan akun sementara tidak tersedia.")
		}
		return
	}

	if user.PasswordHash == nil || !utils.CheckPasswordHash(req.CurrentPassword, *user.PasswordHash) {
		httpx.WriteError(c, http.StatusUnauthorized, "invalid_credentials", "Password saat ini tidak cocok.")
		return
	}

	newHashed, err := utils.HashPassword(req.NewPassword)
	if err != nil {
		slog.Error("password hash generation failed", "request_id", c.GetString("request_id"))
		httpx.WriteInternalError(c)
		return
	}

	err = h.db.Model(&user).Updates(map[string]interface{}{
		"password_hash":        newHashed,
		"must_change_password": false,
		"updated_at":           time.Now(),
	}).Error

	if err != nil {
		slog.Error("password update failed", "request_id", c.GetString("request_id"))
		httpx.WriteError(c, http.StatusServiceUnavailable, "account_update_unavailable", "Password belum dapat diperbarui.")
		return
	}

	// Issue token baru dengan must_change_password=false dan expiry normal
	roleKey := "lapangan"
	if user.Role != nil {
		roleKey = user.Role.RoleKey
	}

	roles, err := h.effectiveRoles(user.ID, roleKey)
	if err != nil {
		slog.Error("password change role lookup failed", "request_id", c.GetString("request_id"))
		httpx.WriteError(c, http.StatusServiceUnavailable, "auth_unavailable", "Hak akses akun sementara tidak dapat dimuat.")
		return
	}
	token, err := utils.GenerateJWT(
		user.ID.String(), user.Username, roleKey, roles, user.RoleID,
		claims.WarehouseID, user.FullName, h.cfg.JWTSecret,
		claims.ManagerUnit, user.GlobalWarehouseAccess, false,
	)
	if err != nil {
		slog.Error("password change token creation failed", "request_id", c.GetString("request_id"))
		httpx.WriteInternalError(c)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Password berhasil diperbarui.",
		"token":   token,
	})
}

// roleForOfficerPosition mengembalikan role_key berdasarkan position_type dan role_title officer.
// Mapping identik dengan Node.js officerAccountProvisioning.js.
func roleForOfficerPosition(positionType, roleTitle string) string {
	normalizedTitle := strings.ToUpper(strings.TrimSpace(roleTitle))
	normalizedTitle = strings.ReplaceAll(normalizedTitle, " ", "")
	if strings.HasPrefix(normalizedTitle, "MANAGERUNIT") {
		return "manager"
	}

	posUpper := strings.ToUpper(strings.TrimSpace(positionType))
	switch posUpper {
	case "MANAGER", "MANAGER_UNIT":
		return "manager"
	case "PEMERIKSA":
		return "pemeriksa"
	case "PIC_GUDANG":
		return "pic_gudang"
	}
	return ""
}

func (h *AuthHandler) effectiveRoles(userID uuid.UUID, primaryRole string) ([]string, error) {
	roles := []string{}
	seen := make(map[string]bool)
	addRole := func(role string) {
		role = strings.ToLower(strings.TrimSpace(role))
		if role != "" && !seen[role] {
			seen[role] = true
			roles = append(roles, role)
		}
	}
	addRole(primaryRole)

	var officers []model.WarehouseOfficer
	if err := h.db.Select("position_type", "role_title").
		Where("user_id = ? AND is_active = ?", userID, true).
		Find(&officers).Error; err != nil {
		return nil, err
	}
	for _, officer := range officers {
		addRole(roleForOfficerPosition(stringVal(officer.PositionType), stringVal(officer.RoleTitle)))
	}
	var globalPositions []string
	if err := h.db.Table("global_warehouse_officer_roles").
		Where("user_id = ? AND is_active = ?", userID, true).
		Pluck("position_type", &globalPositions).Error; err != nil {
		return nil, err
	}
	for _, position := range globalPositions {
		addRole(roleForOfficerPosition(position, ""))
	}
	return roles, nil
}

// temporaryPasswordBytes menentukan panjang acak kata sandi sementara.
const temporaryPasswordBytes = 18

// createTemporaryPassword menghasilkan kata sandi acak yang kuat.
// Menggantikan kata sandi default "123" yang seragam untuk semua petugas.
func createTemporaryPassword() (string, error) {
	buf := make([]byte, temporaryPasswordBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// createUniqueUsername menyusun nama pengguna dari nama petugas dan memastikan
// tidak bentrok dengan nama yang sudah dipakai.
func createUniqueUsername(fullName string, officerID uuid.UUID, occupied map[string]bool) string {
	lower := strings.ToLower(strings.TrimSpace(fullName))

	var builder strings.Builder
	for _, r := range lower {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			builder.WriteRune(r)
		default:
			builder.WriteRune('.')
		}
	}
	base := strings.Trim(builder.String(), ".")
	for strings.Contains(base, "..") {
		base = strings.ReplaceAll(base, "..", ".")
	}
	if len(base) < 3 {
		base = "petugas"
	}
	if len(base) > 90 {
		base = base[:90]
	}

	if !occupied[base] {
		occupied[base] = true
		return base
	}

	suffix := strings.ReplaceAll(officerID.String(), "-", "")[:8]
	candidate := base + "." + suffix
	for occupied[candidate] {
		suffix = strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
		candidate = base + "." + suffix
	}
	occupied[candidate] = true
	return candidate
}

// officerCredential adalah satu baris kredensial yang dikembalikan ke admin.
// Nama field mengikuti kontrak frontend: full_name, username,
// temporary_password, role.
type officerCredential struct {
	FullName          string `json:"full_name"`
	Username          string `json:"username"`
	TemporaryPassword string `json:"temporary_password"`
	Role              string `json:"role"`
}

// ProvisionWarehouseOfficers menangani POST /api/auth/provision-warehouse-officers.
func (h *AuthHandler) ProvisionWarehouseOfficers(c *gin.Context) {
	var officers []model.WarehouseOfficer
	if err := h.db.Where("is_active = ? AND user_id IS NULL", true).Order("officer_name").Find(&officers).Error; err != nil {
		slog.Error("officer provisioning lookup failed", "request_id", c.GetString("request_id"))
		httpx.WriteError(c, http.StatusServiceUnavailable, "account_provisioning_unavailable", "Data petugas sementara tidak dapat dimuat.")
		return
	}

	if len(officers) == 0 {
		c.JSON(http.StatusCreated, gin.H{
			"success":  true,
			"message":  "Tidak ada petugas aktif tanpa akun yang perlu dibuat.",
			"accounts": []officerCredential{},
		})
		return
	}

	roleIDMap := make(map[string]int)
	var roles []model.Role
	if err := h.db.Find(&roles).Error; err != nil {
		slog.Error("officer provisioning role lookup failed", "request_id", c.GetString("request_id"))
		httpx.WriteError(c, http.StatusServiceUnavailable, "account_provisioning_unavailable", "Konfigurasi role sementara tidak dapat dimuat.")
		return
	}
	for _, r := range roles {
		roleIDMap[r.RoleKey] = r.ID
	}

	// Kumpulkan nama pengguna yang sudah terpakai agar tidak bentrok.
	occupied := make(map[string]bool)
	var existing []string
	if err := h.db.Model(&model.User{}).Pluck("username", &existing).Error; err != nil {
		slog.Error("officer provisioning username lookup failed", "request_id", c.GetString("request_id"))
		httpx.WriteError(c, http.StatusServiceUnavailable, "account_provisioning_unavailable", "Data akun sementara tidak dapat dimuat.")
		return
	}
	for _, name := range existing {
		occupied[strings.ToLower(name)] = true
	}

	accounts := make([]officerCredential, 0, len(officers))
	newUsers := make([]model.User, 0, len(officers))
	officerIDs := make([]uuid.UUID, 0, len(officers))

	for _, off := range officers {
		roleKey := roleForOfficerPosition(stringVal(off.PositionType), stringVal(off.RoleTitle))
		if roleKey == "" {
			httpx.WriteError(c, http.StatusConflict, "officer_role_unmapped", "Ada petugas aktif dengan posisi yang belum memiliki pemetaan role.")
			return
		}

		roleID, ok := roleIDMap[roleKey]
		if !ok {
			httpx.WriteError(c, http.StatusConflict, "officer_role_missing", "Role yang dibutuhkan untuk petugas belum dikonfigurasi.")
			return
		}

		password, err := createTemporaryPassword()
		if err != nil {
			slog.Error("temporary credential generation failed", "request_id", c.GetString("request_id"))
			httpx.WriteInternalError(c)
			return
		}
		hash, err := utils.HashPassword(password)
		if err != nil {
			slog.Error("temporary credential hashing failed", "request_id", c.GetString("request_id"))
			httpx.WriteInternalError(c)
			return
		}

		username := createUniqueUsername(off.OfficerName, off.ID, occupied)
		warehouseID := off.WarehouseID

		newUser := model.User{
			ID:                 uuid.New(),
			Username:           username,
			PasswordHash:       &hash,
			FullName:           off.OfficerName,
			PhoneNumber:        off.PhoneNumber,
			RoleID:             roleID,
			PrimaryWarehouseID: &warehouseID,
			IsActive:           true,
			// Akun baru wajib mengganti kata sandi saat pertama kali masuk.
			MustChangePassword: true,
			CreatedAt:          time.Now(),
			UpdatedAt:          time.Now(),
		}

		accounts = append(accounts, officerCredential{
			FullName:          off.OfficerName,
			Username:          username,
			TemporaryPassword: password,
			Role:              roleKey,
		})
		newUsers = append(newUsers, newUser)
		officerIDs = append(officerIDs, off.ID)
	}

	err := h.db.Transaction(func(tx *gorm.DB) error {
		for i := range newUsers {
			if err := tx.Create(&newUsers[i]).Error; err != nil {
				return err
			}
			result := tx.Model(&model.WarehouseOfficer{}).
				Where("id = ? AND user_id IS NULL AND is_active = ?", officerIDs[i], true).
				Update("user_id", newUsers[i].ID)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errOfficerProvisioningConflict
			}
		}
		return nil
	})
	if err != nil {
		slog.Error("officer provisioning transaction failed", "request_id", c.GetString("request_id"))
		if errors.Is(err, errOfficerProvisioningConflict) {
			httpx.WriteError(c, http.StatusConflict, "account_provisioning_conflict", "Akun petugas tidak dapat dibuat karena data berubah atau terjadi konflik.")
		} else {
			httpx.WriteError(c, http.StatusServiceUnavailable, "account_provisioning_unavailable", "Akun petugas sementara tidak dapat dibuat.")
		}
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"success":  true,
		"message":  fmt.Sprintf("%d akun petugas berhasil dibuat. Kata sandi sementara hanya ditampilkan satu kali.", len(accounts)),
		"accounts": accounts,
	})
}

// ResetPendingWarehouseOfficerPasswords menangani
// POST /api/auth/reset-pending-warehouse-officer-passwords.
//
// Endpoint ini sebelumnya tidak ada sehingga tombol reset di layar Akun selalu
// gagal dengan 404. Endpoint hanya menerbitkan ulang kata sandi untuk akun
// petugas yang masih berstatus wajib ganti kata sandi.
func (h *AuthHandler) ResetPendingWarehouseOfficerPasswords(c *gin.Context) {
	var officers []model.WarehouseOfficer
	if err := h.db.
		Where("is_active = ? AND user_id IS NOT NULL", true).
		Order("officer_name").
		Find(&officers).Error; err != nil {
		slog.Error("pending password reset lookup failed", "request_id", c.GetString("request_id"))
		httpx.WriteError(c, http.StatusServiceUnavailable, "password_reset_unavailable", "Data akun petugas sementara tidak dapat dimuat.")
		return
	}

	if len(officers) == 0 {
		c.JSON(http.StatusOK, gin.H{
			"success":  true,
			"message":  "Tidak ada akun petugas tertaut yang perlu direset.",
			"accounts": []officerCredential{},
		})
		return
	}

	// Kumpulkan akun yang masih menunggu penggantian kata sandi.
	userIDs := make([]uuid.UUID, 0, len(officers))
	for _, off := range officers {
		if off.UserID != nil {
			userIDs = append(userIDs, *off.UserID)
		}
	}

	var users []model.User
	if err := h.db.Preload("Role").
		Where("id IN ? AND is_active = ? AND must_change_password = ?", userIDs, true, true).
		Find(&users).Error; err != nil {
		slog.Error("pending password reset account lookup failed", "request_id", c.GetString("request_id"))
		httpx.WriteError(c, http.StatusServiceUnavailable, "password_reset_unavailable", "Data akun petugas sementara tidak dapat dimuat.")
		return
	}

	userByID := make(map[uuid.UUID]model.User, len(users))
	for _, u := range users {
		userByID[u.ID] = u
	}

	// Pastikan posisi petugas selaras dengan role akunnya sebelum mereset.
	type pendingReset struct {
		officer model.WarehouseOfficer
		user    model.User
		role    string
	}
	candidates := make([]pendingReset, 0, len(users))

	for _, off := range officers {
		if off.UserID == nil {
			continue
		}
		user, ok := userByID[*off.UserID]
		if !ok {
			continue
		}
		expectedRole := roleForOfficerPosition(stringVal(off.PositionType), stringVal(off.RoleTitle))
		if expectedRole == "" {
			httpx.WriteError(c, http.StatusConflict, "officer_role_unmapped", "Ada akun petugas yang masih menunggu penggantian kata sandi tetapi posisinya belum memiliki pemetaan role.")
			return
		}
		actualRole := ""
		if user.Role != nil {
			actualRole = user.Role.RoleKey
		}
		if !strings.EqualFold(actualRole, expectedRole) {
			httpx.WriteError(c, http.StatusConflict, "officer_role_mismatch", "Terdapat akun petugas dengan posisi dan role yang tidak sesuai. Hubungi administrator.")
			return
		}
		candidates = append(candidates, pendingReset{officer: off, user: user, role: expectedRole})
	}

	if len(candidates) == 0 {
		c.JSON(http.StatusOK, gin.H{
			"success":  true,
			"message":  "Tidak ada akun petugas yang masih menunggu penggantian kata sandi.",
			"accounts": []officerCredential{},
		})
		return
	}

	accounts := make([]officerCredential, 0, len(candidates))
	passwordHashes := make([]string, 0, len(candidates))

	for _, candidate := range candidates {
		password, err := createTemporaryPassword()
		if err != nil {
			slog.Error("temporary password generation failed", "request_id", c.GetString("request_id"))
			httpx.WriteInternalError(c)
			return
		}
		hash, err := utils.HashPassword(password)
		if err != nil {
			slog.Error("temporary password hashing failed", "request_id", c.GetString("request_id"))
			httpx.WriteInternalError(c)
			return
		}
		passwordHashes = append(passwordHashes, hash)
		accounts = append(accounts, officerCredential{
			FullName:          candidate.officer.OfficerName,
			Username:          candidate.user.Username,
			TemporaryPassword: password,
			Role:              candidate.role,
		})
	}

	err := h.db.Transaction(func(tx *gorm.DB) error {
		for idx, candidate := range candidates {
			result := tx.Model(&model.User{}).
				Where("id = ? AND is_active = ? AND must_change_password = ?", candidate.user.ID, true, true).
				Updates(map[string]interface{}{
					"password_hash":        passwordHashes[idx],
					"must_change_password": true,
					"updated_at":           time.Now(),
				})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errPendingPasswordResetConflict
			}
		}
		return nil
	})
	if err != nil {
		slog.Error("pending password reset transaction failed", "request_id", c.GetString("request_id"))
		if errors.Is(err, errPendingPasswordResetConflict) {
			httpx.WriteError(c, http.StatusConflict, "password_reset_conflict", "Password sementara belum dapat diterbitkan ulang karena data akun berubah atau terjadi konflik.")
		} else {
			httpx.WriteError(c, http.StatusServiceUnavailable, "password_reset_unavailable", "Password sementara belum dapat diterbitkan ulang.")
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":  true,
		"message":  fmt.Sprintf("%d password sementara diterbitkan ulang. Password hanya ditampilkan satu kali.", len(accounts)),
		"accounts": accounts,
	})
}

// stringVal safely dereferences a *string, returning "" if nil.
func stringVal(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// roleName returns a human-readable role name.
func roleName(role *model.Role, fallback string) string {
	if role != nil && role.Name != "" {
		return role.Name
	}
	return fallback
}
