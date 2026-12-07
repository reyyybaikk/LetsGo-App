package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"letsgo-backend-go/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (h *RecipientSigningHandler) authorizedToCreateLink(c *gin.Context, txID uuid.UUID) (bool, error) {
	if h.transactions == nil || h.db == nil {
		return false, nil
	}
	var tx model.Transaction
	if err := h.db.First(&tx, "id = ?", txID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	if validateRecipientWorkflow(&tx) != nil {
		return false, nil
	}
	return h.transactions.canIssueRecipientSigningLink(c, &tx), nil
}

func validateRecipientWorkflow(tx *model.Transaction) error {
	if tx == nil || (!isTUG8VersionTwo(tx) && !isTUG9VersionTwo(tx) && !isTUG34VersionTwo(tx)) {
		return recipientSigningError{status: http.StatusConflict, message: "Tautan penerima hanya tersedia untuk alur TUG-3/4/TUG-8/TUG-9 versi 2."}
	}
	if isTUG34VersionTwo(tx) {
		return recipientSigningError{status: http.StatusConflict, message: "TUG-3/4 tidak menggunakan tanda tangan penerima maupun tautan eksternal."}
	}
	stage := tx.Tug8WorkflowStage
	if isTUG9VersionTwo(tx) {
		stage = tx.Tug9WorkflowStage
	}
	if (tx.Status != "DRAFT" && tx.Status != "NEEDS_CORRECTION") ||
		stage == nil || *stage != "recipient" || tx.SigRecipientURL != nil {
		return recipientSigningError{status: http.StatusConflict, message: "Tahap penerima belum aktif atau sudah ditandatangani."}
	}
	if tx.Status == "NEEDS_CORRECTION" &&
		(tx.CorrectionStage == nil || *tx.CorrectionStage != "recipient") {
		return recipientSigningError{status: http.StatusConflict, message: "Tahap koreksi tidak sesuai dengan penerima."}
	}
	return nil
}

func recipientWorkflowStage(tx *model.Transaction) string {
	return "recipient"
}

func (h *RecipientSigningHandler) workflowTarget(tx *model.Transaction) (*recipientSigningTarget, error) {
	if err := validateRecipientWorkflow(tx); err != nil {
		return nil, err
	}
	var target recipientSigningTarget
	if isTUG8VersionTwo(tx) || isTUG34VersionTwo(tx) {
		if tx.TargetWarehouseID == nil {
			return nil, recipientSigningError{status: http.StatusConflict, message: "Gudang tujuan transaksi belum ditentukan."}
		}
		target.Type = "WAREHOUSE"
		target.ID = tx.TargetWarehouseID.String()
		if err := h.db.Raw("SELECT name FROM public.warehouses WHERE id = ? AND is_active", tx.TargetWarehouseID).
			Scan(&target.Label).Error; err != nil {
			return nil, err
		}
	} else {
		if tx.TargetUnitID == nil {
			return nil, recipientSigningError{status: http.StatusConflict, message: "Unit tujuan transaksi belum ditentukan."}
		}
		target.Type = "OPERATIONAL_UNIT"
		target.ID = tx.TargetUnitID.String()
		if err := h.db.Raw("SELECT unit_name FROM public.operational_units WHERE id = ? AND is_active", tx.TargetUnitID).
			Scan(&target.Label).Error; err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(target.Label) == "" {
		return nil, recipientSigningError{status: http.StatusConflict, message: "Data tempat kerja tujuan tidak aktif atau tidak ditemukan."}
	}
	return &target, nil
}

func (h *RecipientSigningHandler) workflowTargetForSession(session *recipientSigningSession) (*recipientSigningTarget, error) {
	var tx model.Transaction
	if err := h.db.First(&tx, "id = ?", session.TransactionID).Error; err != nil {
		return nil, err
	}
	return h.workflowTarget(&tx)
}

func (h *RecipientSigningHandler) workplaceOptions(tx *model.Transaction) ([]recipientWorkplaceOption, error) {
	target, err := h.workflowTarget(tx)
	if err != nil {
		return nil, err
	}
	if target.Type == "OPERATIONAL_UNIT" {
		return []recipientWorkplaceOption{{
			Type: target.Type, ID: target.ID, Label: target.Label,
		}}, nil
	}
	type warehouseLocation struct {
		ID           uuid.UUID `gorm:"column:id"`
		Latitude     float64   `gorm:"column:latitude"`
		Longitude    float64   `gorm:"column:longitude"`
		AddressNotes *string   `gorm:"column:address_notes"`
	}
	var locations []warehouseLocation
	if err := h.db.Raw(`
		SELECT id, latitude, longitude, address_notes
		FROM public.warehouse_locations
		WHERE warehouse_id = ?
		ORDER BY created_at, id`, tx.TargetWarehouseID).Scan(&locations).Error; err != nil {
		return nil, err
	}
	options := make([]recipientWorkplaceOption, 0, len(locations))
	for index, location := range locations {
		label := ""
		if location.AddressNotes != nil {
			label = strings.TrimSpace(*location.AddressNotes)
		}
		if label == "" {
			label = fmt.Sprintf("Lokasi gudang tujuan %d (%.5f, %.5f)", index+1, location.Latitude, location.Longitude)
		}
		options = append(options, recipientWorkplaceOption{
			Type: "WAREHOUSE_LOCATION", ID: location.ID.String(), Label: label,
		})
	}
	return options, nil
}

func (h *RecipientSigningHandler) workplaceOptionsForSession(session *recipientSigningSession) ([]recipientWorkplaceOption, error) {
	var tx model.Transaction
	if err := h.db.First(&tx, "id = ?", session.TransactionID).Error; err != nil {
		return nil, err
	}
	return h.workplaceOptions(&tx)
}

func workplaceOptionAllowed(options []recipientWorkplaceOption, workplaceType string, workplaceID uuid.UUID) bool {
	_, allowed := findWorkplaceOption(options, workplaceType, workplaceID)
	return allowed
}

func findWorkplaceOption(options []recipientWorkplaceOption, workplaceType string, workplaceID uuid.UUID) (recipientWorkplaceOption, bool) {
	if workplaceID == uuid.Nil {
		return recipientWorkplaceOption{}, false
	}
	for _, option := range options {
		if strings.EqualFold(option.Type, workplaceType) &&
			strings.EqualFold(option.ID, workplaceID.String()) {
			return option, true
		}
	}
	return recipientWorkplaceOption{}, false
}
