package handler

import (
	"log/slog"
	"strings"

	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/utils"

	"github.com/gin-gonic/gin"
)

// isUserWarehouseAuthorized memeriksa apakah pengguna memiliki hak akses ke transaksi berdasarkan unit kerja.
// Role admin atau manager global (tanpa primary warehouse) memiliki akses global.
// Pengguna unit hanya dapat mengakses jika warehouse pengguna cocok dengan source_warehouse_id atau target_warehouse_id.
func isUserWarehouseAuthorized(claims *utils.JWTClaims, tx *model.Transaction) bool {
	if claims == nil {
		return false
	}
	role := strings.ToLower(claims.Role)
	if claims.GlobalWarehouseAccess ||
		role == "admin" ||
		(role == "manager" && !claims.ManagerUnit && claims.WarehouseID == nil) {
		return true
	}
	if claims.WarehouseID == nil || *claims.WarehouseID == "" {
		return false
	}
	userWh := strings.ToLower(strings.TrimSpace(*claims.WarehouseID))
	var srcWh, tgtWh string
	if tx.SourceWarehouseID != nil {
		srcWh = strings.ToLower(tx.SourceWarehouseID.String())
	}
	if tx.TargetWarehouseID != nil {
		tgtWh = strings.ToLower(tx.TargetWarehouseID.String())
	}
	return (srcWh != "" && userWh == srcWh) || (tgtWh != "" && userWh == tgtWh)
}

// canSignStage menentukan tahap tanda tangan yang tersedia bagi pengguna.
func (h *TransactionHandler) canSignStage(c *gin.Context, tx *model.Transaction) *string {
	claims := currentClaims(c)
	if claims == nil {
		return nil
	}

	// Role admin hanya bertugas sebagai pemantau/audit, dilarang mengisi tanda tangan
	if claims.HasRole("admin") {
		return nil
	}

	if isTUG8VersionTwo(tx) {
		if tx.Status != "DRAFT" && tx.Status != "NEEDS_CORRECTION" {
			return nil
		}
		if tx.Tug8WorkflowStage != nil && *tx.Tug8WorkflowStage == "recipient" {
			return nil
		}
		if tx.Tug8WorkflowStage == nil || !h.canSignTUG8Stage(c, tx, *tx.Tug8WorkflowStage) {
			return nil
		}
		return tx.Tug8WorkflowStage
	}

	// Alur TUG-3/4 memakai tanda tangan internal PIC Gudang pada tahap Penerima.
	if isTUG34VersionTwo(tx) {
		if tx.Status != "DRAFT" && tx.Status != "NEEDS_CORRECTION" {
			return nil
		}
		if tx.Tug9WorkflowStage == nil || !h.canSignTUG34Stage(c, tx, *tx.Tug9WorkflowStage) {
			return nil
		}
		return tx.Tug9WorkflowStage
	}

	// Pembatasan unit kerja untuk workflow lain: TUG-3/4 v2 sudah memeriksa
	// penugasan spesifik tahap, termasuk role global yang terdaftar di database.
	if !isUserWarehouseAuthorized(claims, tx) {
		return nil
	}

	// Alur tanda tangan bertahap TUG-9 versi 2.
	if isTUG9VersionTwo(tx) {
		if tx.Status != "DRAFT" && tx.Status != "NEEDS_CORRECTION" {
			return nil
		}
		stageValue := tx.Tug9WorkflowStage
		if stageValue == nil {
			return nil
		}
		stage := *stageValue
		allowed := map[string]string{
			"approval":       "manager",
			"warehouse_head": "pic_gudang",
			"inspector":      "pemeriksa",
		}
		if claims.HasRole(allowed[stage]) {
			return &stage
		}
		return nil
	}

	// Alur dokumen bertahap standar (TUG 4, TUG 8, TUG 9 V1, TUG 10)
	switch tx.Status {
	case "DRAFT":
		if tx.SigInspectorURL == nil && claims.HasRole("pemeriksa") {
			s := "inspector"
			return &s
		}
		if tx.SigRecipientURL == nil && (claims.HasRole("lapangan") || claims.HasRole("pic_gudang")) {
			s := "recipient"
			return &s
		}
	case "SUBMITTED":
		if tx.SigVerificationURL == nil && claims.HasRole("pemeriksa") {
			s := "verification"
			return &s
		}
	case "VERIFIED":
		if tx.SigApprovalURL == nil && claims.HasRole("manager") {
			s := "approval"
			return &s
		}
	case "NEEDS_CORRECTION":
		if tx.CorrectionStage != nil {
			corrStage := *tx.CorrectionStage
			switch corrStage {
			case "inspector", "verification":
				if claims.HasRole("pemeriksa") {
					return &corrStage
				}
			case "recipient":
				if claims.HasRole("lapangan") || claims.HasRole("pic_gudang") {
					return &corrStage
				}
			case "approval":
				if claims.HasRole("manager") {
					return &corrStage
				}
			case "warehouse_head":
				if claims.HasRole("pic_gudang") {
					return &corrStage
				}
			}
		}
	}
	return nil
}

func (h *TransactionHandler) canIssueRecipientSigningLink(c *gin.Context, tx *model.Transaction) bool {
	claims := currentClaims(c)
	userID := actorID(c)
	if claims == nil || userID == nil || claims.HasRole("admin") ||
		!isUserWarehouseAuthorized(claims, tx) {
		return false
	}
	if isTUG8VersionTwo(tx) {
		return tx.Tug8WorkflowStage != nil && *tx.Tug8WorkflowStage == "recipient" &&
			(tx.Status == "DRAFT" || tx.Status == "NEEDS_CORRECTION") &&
			(tx.Status != "NEEDS_CORRECTION" ||
				(tx.CorrectionStage != nil && *tx.CorrectionStage == "recipient")) &&
			h.canSignTUG8Stage(c, tx, "recipient")
	}
	if isTUG34VersionTwo(tx) {
		return false
	}
	if !isTUG9VersionTwo(tx) || !claims.HasRole("lapangan") {
		return false
	}
	if h.db == nil || tx.Tug9WorkflowStage == nil || *tx.Tug9WorkflowStage != "recipient" ||
		(tx.Status != "DRAFT" && tx.Status != "NEEDS_CORRECTION") ||
		(tx.Status == "NEEDS_CORRECTION" &&
			(tx.CorrectionStage == nil || *tx.CorrectionStage != "recipient")) {
		return false
	}

	var allowed bool
	err := h.db.Raw(`
		SELECT EXISTS (
			SELECT 1
			FROM public.users AS account
			JOIN public.roles AS role ON role.id = account.role_id
			LEFT JOIN public.operational_units AS target_unit ON target_unit.id = ?
			WHERE account.id = ?
			  AND account.is_active
			  AND role.role_key = 'lapangan'
			  AND account.primary_warehouse_id IN (
			      ?, COALESCE(target_unit.warehouse_id, ?)
			  )
		)`,
		tx.TargetUnitID, *userID, tx.SourceWarehouseID, tx.TargetWarehouseID,
	).Scan(&allowed).Error
	if err != nil {
		slog.Error("failed to evaluate TUG-9 recipient link assignment", "error", err)
		return false
	}
	return allowed
}

func (h *TransactionHandler) canSignTUG8Stage(c *gin.Context, tx *model.Transaction, stage string) bool {
	userID := actorID(c)
	if h.db == nil || userID == nil || tx.SourceWarehouseID == nil || tx.TargetWarehouseID == nil {
		return false
	}

	var query string
	switch stage {
	case "approval":
		query = `
				SELECT EXISTS (
					SELECT 1
					FROM public.users AS account
					JOIN public.roles AS role ON role.id = account.role_id
					WHERE account.id = ?
					  AND account.is_active
					  AND role.role_key = 'manager'
					  AND (
					      account.primary_warehouse_id = ?
					      OR EXISTS (
					          SELECT 1
					          FROM public.warehouse_officers AS officer
					          WHERE officer.user_id = account.id
					            AND officer.warehouse_id = ?
					            AND officer.position_type = 'MANAGER'
					            AND officer.is_active
					      )
					  )
				)`
		return h.tug8SignerQueryAllowed(query, *userID, *tx.TargetWarehouseID, *tx.TargetWarehouseID)
	case "warehouse_head":
		query = `
				SELECT EXISTS (
					SELECT 1
					FROM public.users AS account
					JOIN public.roles AS role ON role.id = account.role_id
					WHERE account.id = ?
					  AND account.is_active
					  AND lower(btrim(account.username)) = 'sofyan.hartopo'
					  AND role.role_key = 'pic_gudang'
					  AND (
					      account.primary_warehouse_id = ?
					      OR EXISTS (
					          SELECT 1
					          FROM public.warehouse_officers AS officer
					          WHERE officer.user_id = account.id
					            AND officer.warehouse_id = ?
					            AND officer.position_type = 'PIC_GUDANG'
					            AND officer.is_active
					            AND NULLIF(btrim(officer.role_title), '') IS NOT NULL
					      )
					      OR EXISTS (
					          SELECT 1
					          FROM public.global_warehouse_officer_roles AS global_role
					          WHERE global_role.user_id = account.id
					            AND global_role.position_type = 'PIC_GUDANG'
					            AND global_role.is_active
					      )
					  )
				)`
		return h.tug8SignerQueryAllowed(query, *userID, *tx.SourceWarehouseID, *tx.SourceWarehouseID)
	case "inspector":
		query = `
				SELECT EXISTS (
					SELECT 1
					FROM public.users AS account
					JOIN public.roles AS role ON role.id = account.role_id
					WHERE account.id = ?
					  AND account.is_active
					  AND role.role_key = 'pemeriksa'
					  AND (
					      account.primary_warehouse_id = ?
					      OR EXISTS (
					          SELECT 1
					          FROM public.warehouse_officers AS officer
					          WHERE officer.user_id = account.id
					            AND officer.warehouse_id = ?
					            AND officer.position_type = 'PEMERIKSA'
					            AND officer.is_active
					      )
					      OR EXISTS (
					          SELECT 1
					          FROM public.global_warehouse_officer_roles AS global_role
					          WHERE global_role.user_id = account.id
					            AND global_role.position_type = 'PEMERIKSA'
					            AND global_role.is_active
					      )
					  )
				)`
		return h.tug8SignerQueryAllowed(query, *userID, *tx.SourceWarehouseID, *tx.SourceWarehouseID)
	case "recipient":
		query = `
				SELECT EXISTS (
					SELECT 1
					FROM public.users AS account
					JOIN public.roles AS role ON role.id = account.role_id
					WHERE account.id = ?
					  AND account.is_active
					  AND (
					      (
					          role.role_key = 'pic_gudang'
					          AND (
					              account.primary_warehouse_id = ?
					              OR EXISTS (
					                  SELECT 1
					                  FROM public.warehouse_officers AS officer
					                  WHERE officer.user_id = account.id
					                    AND officer.warehouse_id = ?
					                    AND officer.position_type = 'PIC_GUDANG'
					                    AND officer.is_active
					              )
					          )
					      )
					      OR EXISTS (
					          SELECT 1
					          FROM public.global_warehouse_officer_roles AS global_role
					          WHERE global_role.user_id = account.id
					            AND global_role.position_type = 'PIC_GUDANG'
					            AND global_role.is_active
					      )
					  )
				)`
		return h.tug8SignerQueryAllowed(query, *userID, *tx.TargetWarehouseID, *tx.TargetWarehouseID)
	default:
		return false
	}
}

func (h *TransactionHandler) canSignTUG34Stage(c *gin.Context, tx *model.Transaction, stage string) bool {
	userID := actorID(c)
	if h.db == nil || userID == nil || tx.TargetWarehouseID == nil {
		return false
	}

	if stage == "warehouse_head" {
		return h.tug8SignerQueryAllowed(`
			SELECT EXISTS (
				SELECT 1
				FROM public.users AS account
				JOIN public.roles AS role ON role.id = account.role_id
				WHERE account.id = ?
				  AND account.is_active
				  AND lower(btrim(account.username)) = 'sofyan.hartopo'
				  AND role.role_key = 'pic_gudang'
				  AND (
				      account.primary_warehouse_id = ?
				      OR EXISTS (
				          SELECT 1 FROM public.warehouse_officers AS officer
				          WHERE officer.user_id = account.id
				            AND officer.warehouse_id = ?
				            AND officer.position_type = 'PIC_GUDANG'
				            AND officer.is_active
				      )
				      OR EXISTS (
				          SELECT 1 FROM public.global_warehouse_officer_roles AS global_role
				          WHERE global_role.user_id = account.id
				            AND global_role.position_type = 'PIC_GUDANG'
				            AND global_role.is_active
				      )
				  )
			)`, *userID, *tx.TargetWarehouseID, *tx.TargetWarehouseID)
	}

	var isNorman bool
	if err := h.db.Raw(`
		SELECT EXISTS (
			SELECT 1 FROM public.users
			WHERE id = ? AND lower(btrim(username)) = 'norman'
		)`, *userID).Scan(&isNorman).Error; err != nil {
		slog.Error("failed to evaluate TUG-3/4 local signer assignment", "error", err)
		return false
	}
	if isNorman {
		positionType := map[string]string{
			"inspector": "PEMERIKSA",
			"approval":  "MANAGER",
		}[stage]
		roleKey := map[string]string{
			"inspector": "pemeriksa",
			"approval":  "manager",
		}[stage]
		query := `
			SELECT EXISTS (
				SELECT 1
				FROM public.users AS account
				JOIN public.roles AS role ON role.id = account.role_id
				JOIN public.warehouse_officers AS officer
				  ON officer.user_id = account.id
				 AND officer.warehouse_id = ?
				 AND officer.is_active
				WHERE account.id = ?
				  AND account.is_active
				  AND role.role_key = ?
				  AND (? = '' OR officer.position_type = ?)
			)`
		if stage == "recipient" {
			roleKey = "pic_gudang"
			query = `
				SELECT EXISTS (
					SELECT 1
					FROM public.users AS account
					JOIN public.roles AS role ON role.id = account.role_id
					JOIN public.warehouse_officers AS officer
					  ON officer.user_id = account.id
					 AND officer.warehouse_id = ?
					 AND officer.is_active
					 AND officer.position_type = 'PIC_GUDANG'
					WHERE account.id = ?
					  AND account.is_active
					  AND role.role_key = 'pic_gudang'
				)`
			return h.tug8SignerQueryAllowed(query, *tx.TargetWarehouseID, *userID)
		}
		if roleKey == "" {
			return false
		}
		return h.tug8SignerQueryAllowed(query, *tx.TargetWarehouseID, *userID, roleKey, positionType, positionType)
	}

	var query string
	switch stage {
	case "approval":
		query = `
				SELECT EXISTS (
					SELECT 1
					FROM public.users AS account
					JOIN public.roles AS role ON role.id = account.role_id
					WHERE account.id = ?
					  AND account.is_active
					  AND role.role_key = 'manager'
					  AND (
					      account.primary_warehouse_id = ?
					      OR EXISTS (
					          SELECT 1
					          FROM public.warehouse_officers AS officer
					          WHERE officer.user_id = account.id
					            AND officer.warehouse_id = ?
					            AND officer.position_type = 'MANAGER'
					            AND officer.is_active
					      )
					      OR EXISTS (
					          SELECT 1
					          FROM public.global_warehouse_officer_roles AS global_role
					          WHERE global_role.user_id = account.id
					            AND global_role.position_type = 'MANAGER'
					            AND global_role.is_active
					      )
					  )
				)`
		return h.tug8SignerQueryAllowed(query, *userID, *tx.TargetWarehouseID, *tx.TargetWarehouseID)
	case "warehouse_head":
		query = `
				SELECT EXISTS (
					SELECT 1
					FROM public.users AS account
					JOIN public.roles AS role ON role.id = account.role_id
					WHERE account.id = ?
					  AND account.is_active
					  AND role.role_key = 'pic_gudang'
					  AND (
					      account.primary_warehouse_id = ?
					      OR EXISTS (
					          SELECT 1
					          FROM public.warehouse_officers AS officer
					          WHERE officer.user_id = account.id
					            AND officer.warehouse_id = ?
					            AND officer.position_type = 'PIC_GUDANG'
					            AND officer.is_active
					      )
					      OR EXISTS (
					          SELECT 1
					          FROM public.global_warehouse_officer_roles AS global_role
					          WHERE global_role.user_id = account.id
					            AND global_role.position_type = 'PIC_GUDANG'
					            AND global_role.is_active
					      )
					  )
				)`
		return h.tug8SignerQueryAllowed(query, *userID, *tx.TargetWarehouseID, *tx.TargetWarehouseID)
	case "inspector":
		query = `
				SELECT EXISTS (
					SELECT 1
					FROM public.users AS account
					JOIN public.roles AS role ON role.id = account.role_id
					WHERE account.id = ?
					  AND account.is_active
					  AND role.role_key = 'pemeriksa'
					  AND (
					      account.primary_warehouse_id = ?
					      OR EXISTS (
					          SELECT 1
					          FROM public.warehouse_officers AS officer
					          WHERE officer.user_id = account.id
					            AND officer.warehouse_id = ?
					            AND officer.position_type = 'PEMERIKSA'
					            AND officer.is_active
					      )
					      OR EXISTS (
					          SELECT 1
					          FROM public.global_warehouse_officer_roles AS global_role
					          WHERE global_role.user_id = account.id
					            AND global_role.position_type = 'PEMERIKSA'
					            AND global_role.is_active
					      )
					  )
				)`
		return h.tug8SignerQueryAllowed(query, *userID, *tx.TargetWarehouseID, *tx.TargetWarehouseID)
	case "recipient":
		query = `
				SELECT EXISTS (
					SELECT 1
					FROM public.users AS account
					JOIN public.roles AS role ON role.id = account.role_id
					WHERE account.id = ?
					  AND account.is_active
					  AND role.role_key = 'pic_gudang'
					  AND (
					      account.primary_warehouse_id = ?
					      OR EXISTS (
					          SELECT 1
					          FROM public.warehouse_officers AS officer
					          WHERE officer.user_id = account.id
					            AND officer.warehouse_id = ?
					            AND officer.position_type = 'PIC_GUDANG'
					            AND officer.is_active
					      )
					      OR EXISTS (
					          SELECT 1
					          FROM public.global_warehouse_officer_roles AS global_role
					          WHERE global_role.user_id = account.id
					            AND global_role.position_type = 'PIC_GUDANG'
					            AND global_role.is_active
					      )
					  )
				)`
		return h.tug8SignerQueryAllowed(query, *userID, *tx.TargetWarehouseID, *tx.TargetWarehouseID)
	default:
		return false
	}
}

func (h *TransactionHandler) tug8SignerQueryAllowed(query string, args ...interface{}) bool {
	var allowed bool
	if err := h.db.Raw(query, args...).Scan(&allowed).Error; err != nil {
		slog.Error("failed to evaluate warehouse signer assignment", "error", err)
		return false
	}
	return allowed
}

// canVerify menentukan apakah pengguna boleh melakukan verifikasi.
func (h *TransactionHandler) canVerify(c *gin.Context, tx *model.Transaction) bool {
	claims := currentClaims(c)
	if claims == nil {
		return false
	}
	if claims.HasRole("admin") {
		return false
	}
	if !isUserWarehouseAuthorized(claims, tx) {
		return false
	}
	if tx.Status == "SUBMITTED" && (claims.HasRole("pemeriksa") || claims.HasRole("pic_gudang")) {
		return true
	}
	return false
}
