package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func TestWorkflowErrorDoesNotTreatMissingExecutableAsConflict(t *testing.T) {
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)

	workflowError(context, errors.New(`LibreOffice tidak ditemukan: exec: "soffice": executable file not found in %PATH%`), "Dokumen belum dapat dipublikasikan.")

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d; ingin %d", recorder.Code, http.StatusInternalServerError)
	}
	if len(context.Errors) != 1 {
		t.Fatalf("jumlah error yang dicatat = %d; ingin 1", len(context.Errors))
	}
}

func TestWorkflowErrorMapsInvalidTUG8DateToBadRequest(t *testing.T) {
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)

	workflowError(context, errors.New(`tanggal transaksi TUG-8 "invalid" tidak valid`), "Dokumen belum dapat dipublikasikan.")

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; ingin %d", recorder.Code, http.StatusBadRequest)
	}
	var response map[string]interface{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response["message"] != "Tanggal transaksi TUG-8 tidak valid. Periksa kembali tanggal transaksi." {
		t.Fatalf("pesan = %v; tidak sesuai pesan validasi tanggal", response["message"])
	}
}

func TestWorkflowErrorExplainsMissingDigitalSignatureAudit(t *testing.T) {
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)

	workflowError(context, errors.New("catatan tanda tangan warehouse_head tidak ditemukan"), "Dokumen belum dapat dipublikasikan.")

	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d; ingin %d", recorder.Code, http.StatusConflict)
	}
	var response map[string]interface{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	want := "Riwayat audit tanda tangan digital belum lengkap. Minta administrator memeriksa tahap tanda tangan yang belum tercatat sebelum menerbitkan dokumen."
	if response["message"] != want {
		t.Fatalf("pesan = %v; ingin %q", response["message"], want)
	}
}

func TestWorkflowErrorExplainsMissingTUG8InspectorAssignment(t *testing.T) {
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)

	workflowError(
		context,
		errors.New("Account is not an active inspector for the source warehouse (SQLSTATE P0001)"),
		"Konfirmasi tanda tangan belum dapat disimpan.",
	)

	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d; ingin %d", recorder.Code, http.StatusConflict)
	}
	var response map[string]interface{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	want := "Akun belum memenuhi role Pemeriksa dan cakupan gudang asal yang diwajibkan. Minta administrator memeriksa role, gudang utama, dan penugasan Pemeriksa."
	if response["message"] != want {
		t.Fatalf("pesan = %v; ingin %q", response["message"], want)
	}
	precheckMessage := "Tanda tangan Kepala Gudang TUG-8 hanya dapat dilakukan akun sofyan.hartopo dengan role PIC Gudang dan cakupan gudang asal yang aktif."
	if got := tug8SignerAssignmentMessage("warehouse_head"); got != precheckMessage {
		t.Fatalf("pesan precheck = %q; ingin %q", got, precheckMessage)
	}
}

func TestWorkflowErrorExplainsTUG8ReceivingPICRequirement(t *testing.T) {
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)

	workflowError(
		context,
		errors.New("Account is not an active receiving warehouse PIC (SQLSTATE P0001)"),
		"Konfirmasi tanda tangan belum dapat disimpan.",
	)

	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d; ingin %d", recorder.Code, http.StatusConflict)
	}
	var response map[string]interface{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	want := "Tahap penerimaan hanya dapat ditandatangani PIC Gudang tujuan dengan cakupan aktif, atau PIC global yang ditetapkan."
	if response["message"] != want {
		t.Fatalf("pesan = %v; ingin %q", response["message"], want)
	}
}

func TestCanSignTUG9StageWithSecondaryRoleAndGlobalWarehouseAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Set("user", &utils.JWTClaims{
		Role:                  "pic_gudang",
		Roles:                 []string{"pic_gudang", "pemeriksa"},
		GlobalWarehouseAccess: true,
	})

	version := int16(2)
	stage := "inspector"
	tx := &model.Transaction{
		DocType:             "TUG9_PEMAKAIAN",
		Tug9WorkflowVersion: &version,
		Tug9WorkflowStage:   &stage,
		Status:              "DRAFT",
	}

	got := NewTransactionHandler(nil).canSignStage(context, tx)
	if got == nil || *got != stage {
		t.Fatalf("stage yang dapat ditandatangani = %v; ingin %q", got, stage)
	}
	if !isUserWarehouseAuthorized(currentClaims(context), tx) {
		t.Fatal("akun dengan cakupan global seharusnya berwenang pada transaksi unit mana pun")
	}
}

func TestWorkflowErrorExplainsTUG8WarehouseHeadRestriction(t *testing.T) {
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)

	workflowError(
		context,
		errors.New("Account is not the designated TUG-8 warehouse head (SQLSTATE P0001)"),
		"Konfirmasi tanda tangan belum dapat disimpan.",
	)

	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d; ingin %d", recorder.Code, http.StatusConflict)
	}
	var response map[string]interface{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	want := "Tanda tangan Kepala Gudang TUG-8 hanya dapat dilakukan akun sofyan.hartopo."
	if response["message"] != want {
		t.Fatalf("pesan = %v; ingin %q", response["message"], want)
	}
}

func TestCanSignTUG8VersionTwoFailsClosedWithoutAssignmentDatabase(t *testing.T) {
	gin.SetMode(gin.TestMode)
	version := int16(2)
	tests := []struct {
		stage string
		role  string
	}{
		{stage: "warehouse_head", role: "pic_gudang"},
		{stage: "inspector", role: "pemeriksa"},
		{stage: "recipient", role: "pic_gudang"},
		{stage: "approval", role: "manager"},
	}

	for _, tt := range tests {
		t.Run(tt.stage+"/"+tt.role, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			context, _ := gin.CreateTestContext(recorder)
			context.Set("user", &utils.JWTClaims{
				ID:                    "ba7d25eb-c49d-4c8a-88b0-6ba45f9cacbd",
				Role:                  tt.role,
				GlobalWarehouseAccess: true,
			})

			stage := tt.stage
			sourceID := uuid.New()
			targetID := uuid.New()
			tx := &model.Transaction{
				DocType:             "TUG8_MUTASI_KELUAR",
				Tug8WorkflowVersion: &version,
				Tug8WorkflowStage:   &stage,
				Status:              "DRAFT",
				SourceWarehouseID:   &sourceID,
				TargetWarehouseID:   &targetID,
			}

			got := NewTransactionHandler(nil).canSignStage(context, tx)
			if got != nil {
				t.Fatalf("role saja tidak cukup untuk mengaktifkan tombol; stage = %q", *got)
			}
		})
	}
}
