package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func TestValidateRecipientWorkflowOnlyAllowsActiveExternalRecipientStage(t *testing.T) {
	stage := "recipient"
	correctionStage := "recipient"
	version := int16(2)
	tests := []struct {
		name string
		tx   model.Transaction
		want int
	}{
		{
			name: "tug8 recipient stage",
			tx: model.Transaction{
				DocType: "TUG8_MUTASI_KELUAR", Status: "DRAFT",
				Tug8WorkflowVersion: &version, Tug8WorkflowStage: &stage,
			},
		},
		{
			name: "tug9 recipient correction stage",
			tx: model.Transaction{
				DocType: "TUG9_PEMAKAIAN", Status: "NEEDS_CORRECTION",
				Tug9WorkflowVersion: &version, Tug9WorkflowStage: &stage,
				CorrectionStage: &correctionStage,
			},
		},
		{
			name: "wrong workflow stage",
			tx: model.Transaction{
				DocType: "TUG8_MUTASI_KELUAR", Status: "DRAFT",
				Tug8WorkflowVersion: &version, Tug8WorkflowStage: stringPointer("inspector"),
			},
			want: http.StatusConflict,
		},
		{
			name: "correction stage mismatch",
			tx: model.Transaction{
				DocType: "TUG9_PEMAKAIAN", Status: "NEEDS_CORRECTION",
				Tug9WorkflowVersion: &version, Tug9WorkflowStage: &stage,
				CorrectionStage: stringPointer("inspector"),
			},
			want: http.StatusConflict,
		},
		{
			name: "already signed",
			tx: model.Transaction{
				DocType: "TUG8_MUTASI_KELUAR", Status: "DRAFT",
				Tug8WorkflowVersion: &version, Tug8WorkflowStage: &stage,
				SigRecipientURL: stringPointer("storage://signature.png"),
			},
			want: http.StatusConflict,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateRecipientWorkflow(&test.tx)
			if test.want == 0 && err != nil {
				t.Fatalf("validateRecipientWorkflow() error = %v", err)
			}
			if test.want != 0 {
				signingErr, ok := err.(recipientSigningError)
				if !ok || signingErr.status != test.want {
					t.Fatalf("validateRecipientWorkflow() error = %#v, want status %d", err, test.want)
				}
			}
		})
	}
}

func TestValidateRecipientWorkflowDisablesExternalTUG34RecipientSigning(t *testing.T) {
	version := int16(2)
	tests := []model.Transaction{
		{
			DocType: "TUG3_4_PENERIMAAN", Status: "DRAFT",
			Tug9WorkflowVersion: &version, Tug9WorkflowStage: stringPointer("recipient"),
		},
		{
			DocType: "TUG3_4_PENERIMAAN", Status: "APPROVED",
			Tug9WorkflowVersion: &version, Tug9WorkflowStage: stringPointer("ready"),
			PdfTug3URL:            stringPointer("storage://documents/tug3.pdf"),
			PhotoItemURL:          stringPointer("storage://photos/item.png"),
			PhotoDeliveryOrderURL: stringPointer("storage://photos/delivery.png"),
			SigRecipientURL:       stringPointer("storage://signatures/recipient.png"),
		},
	}
	for _, tx := range tests {
		err := validateRecipientWorkflow(&tx)
		signingErr, ok := err.(recipientSigningError)
		if !ok || signingErr.status != http.StatusConflict {
			t.Fatalf("validateRecipientWorkflow() error = %#v, want conflict for external TUG-3/4 signing", err)
		}
	}
}

func TestTUG34RecipientLinkIsNotAvailableForPICGudang(t *testing.T) {
	gin.SetMode(gin.TestMode)
	warehouseID := uuid.New()
	userID := uuid.NewString()
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Set("user", &utils.JWTClaims{
		ID:          userID,
		Role:        "pic_gudang",
		WarehouseID: stringPointer(warehouseID.String()),
	})
	version := int16(2)
	stage := "recipient"
	tx := &model.Transaction{
		DocType:             "TUG3_4_PENERIMAAN",
		Status:              "DRAFT",
		Tug9WorkflowVersion: &version,
		Tug9WorkflowStage:   &stage,
		TargetWarehouseID:   &warehouseID,
	}

	if NewTransactionHandler(nil).canIssueRecipientSigningLink(context, tx) {
		t.Fatal("TUG-3/4 PIC Gudang recipient stage must not expose an external signing link")
	}
}

func TestWorkplaceOptionMustMatchDestinationTypeAndID(t *testing.T) {
	id := uuid.New()
	options := []recipientWorkplaceOption{
		{Type: "WAREHOUSE_LOCATION", ID: id.String(), Label: "Gudang tujuan"},
	}
	if !workplaceOptionAllowed(options, "warehouse_location", id) {
		t.Fatal("case-insensitive destination workplace should be allowed")
	}
	if workplaceOptionAllowed(options, "OPERATIONAL_UNIT", id) {
		t.Fatal("workplace with a different type should not be allowed")
	}
	if workplaceOptionAllowed(options, "WAREHOUSE_LOCATION", uuid.New()) {
		t.Fatal("workplace outside the transaction target should not be allowed")
	}
}

func TestRecipientSigningSessionMustBeActiveAndUnconsumed(t *testing.T) {
	future := time.Now().Add(time.Hour)
	now := time.Now()
	session := recipientSigningSession{IsActive: true, ExpiresAt: future}
	if !sessionIsActive(&session, now) {
		t.Fatal("unexpired active session should be usable")
	}
	session.ConsumedAt = &now
	if sessionIsActive(&session, now) {
		t.Fatal("consumed session should not be usable")
	}
	session.ConsumedAt = nil
	session.RevokedAt = &now
	if sessionIsActive(&session, now) {
		t.Fatal("revoked session should not be usable")
	}
	session.RevokedAt = nil
	session.ExpiresAt = now
	if sessionIsActive(&session, now) {
		t.Fatal("expired session should not be usable")
	}
}

func TestExternalRecipientStageDoesNotExposeInternalSignAction(t *testing.T) {
	gin.SetMode(gin.TestMode)
	warehouseID := uuid.New().String()
	user := &utils.JWTClaims{
		ID: uuid.NewString(), Role: "lapangan",
		WarehouseID: &warehouseID,
	}
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Set("user", user)
	version := int16(2)
	stage := "recipient"
	targetUnit := uuid.New()
	tx := &model.Transaction{
		DocType: "TUG9_PEMAKAIAN", Status: "DRAFT",
		Tug9WorkflowVersion: &version, Tug9WorkflowStage: &stage,
		SourceWarehouseID: uuidPointer(uuid.MustParse(warehouseID)),
		TargetUnitID:      &targetUnit,
	}
	handler := NewTransactionHandler(nil)
	if got := handler.canSignStage(context, tx); got != nil {
		t.Fatalf("canSignStage() = %v, want nil for external recipient stage", *got)
	}
	if handler.canIssueRecipientSigningLink(context, tx) {
		t.Fatal("recipient link was available without a database-backed active-account check")
	}

	tx.CorrectionStage = stringPointer("inspector")
	tx.Status = "NEEDS_CORRECTION"
	if handler.canIssueRecipientSigningLink(context, tx) {
		t.Fatal("recipient link was available for a different correction stage")
	}
}

func uuidPointer(value uuid.UUID) *uuid.UUID { return &value }
