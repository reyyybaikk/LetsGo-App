package handler

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"letsgo-backend-go/internal/documentverification"
	"letsgo-backend-go/internal/model"
	"letsgo-backend-go/pkg/utils"
)

func TestTUG34SignatureVerificationStagesExcludeRecipient(t *testing.T) {
	version := int16(2)
	tx := &model.Transaction{
		DocType:             "TUG3_4_PENERIMAAN",
		Tug9WorkflowVersion: &version,
	}
	want := []string{"warehouse_head", "inspector", "approval"}

	if got := strings.Join(tug9SignatureVerificationStages(tx), ","); got != strings.Join(want, ",") {
		t.Fatalf("TUG-3/4 verification stages = %q; want %q", got, strings.Join(want, ","))
	}
}

func TestOtherWorkflowVerificationStagesKeepRecipient(t *testing.T) {
	tx := &model.Transaction{DocType: "TUG9_PEMAKAIAN"}
	want := []string{"warehouse_head", "inspector", "recipient", "approval"}

	if got := strings.Join(tug9SignatureVerificationStages(tx), ","); got != strings.Join(want, ",") {
		t.Fatalf("other workflow verification stages = %q; want %q", got, strings.Join(want, ","))
	}
}

func TestTUG9ApproverNameUsesAuthenticatedAccount(t *testing.T) {
	tests := []struct {
		name   string
		claims *utils.JWTClaims
		want   string
	}{
		{
			name:   "full name",
			claims: &utils.JWTClaims{FullName: "  Manager Unit  ", Username: "manager"},
			want:   "Manager Unit",
		},
		{
			name:   "username fallback",
			claims: &utils.JWTClaims{Username: "manager"},
			want:   "manager",
		},
		{
			name: "missing identity",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := signerAccountName(test.claims); got != test.want {
				t.Errorf("signerAccountName() = %q; want %q", got, test.want)
			}
		})
	}
}

func TestTUG34ProjectCategoriesAndCommitteeRosters(t *testing.T) {
	tests := []struct {
		category   string
		wantNames  []string
		wantTitles []string
	}{
		{
			category: "KIT_AMC",
			wantNames: []string{
				"Gusti M. Noor Arifin", "Sofyan Hartopo", "Agus Tego Santoso",
				"Muchlis Aditya", "Maolana Ikhwani",
			},
			wantTitles: []string{
				"Asman Ops KIT", "TL Adm. Log", "MUL KIT Tersebar KSKT",
				"Adm. Log KIT", "TL Pusat Listrik Kotabaru",
			},
		},
		{
			category: "DISTRIBUSI",
			wantNames: []string{
				"Akbar Kurnia Octavianto", "Sofyan Hartopo", "Suharji",
				"Norman", "Siti Syeva",
			},
			wantTitles: []string{
				"MUL BJM", "TL Adm. Log", "TL Ops UL BJM",
				"Admin Logistik / PIC Gudang", "Operator Beyond KWH",
			},
		},
		{
			category: "GI_GP",
			wantNames: []string{
				"Albar Ma'rifat", "Sofyan Hartopo", "Septiana Dewi Lestari",
				"M. Iqbal Rizkyawan", "Rizki Sesario",
			},
			wantTitles: []string{
				"Asman Ops Distribusi, Transmisi & Pelayanan Pelanggan", "TL Adm. Log",
				"TL Keuangan & Adm.", "Koord. GI 20 kV KSKT", "Koord. PGP Transmisi KSKT",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.category, func(t *testing.T) {
			if !validTUG34ProjectCategory(test.category) {
				t.Fatalf("validTUG34ProjectCategory(%q) = false", test.category)
			}
			committee, err := tug34CommitteeForProject(test.category)
			if err != nil {
				t.Fatalf("tug34CommitteeForProject() error = %v", err)
			}
			if len(committee) != len(test.wantNames) {
				t.Fatalf("committee length = %d; want %d", len(committee), len(test.wantNames))
			}
			for i, member := range committee {
				wantRole := []string{"Anggota1", "Anggota2", "Anggota3", "Anggota4", "Anggota5"}[i]
				if member.Name != test.wantNames[i] ||
					member.Position != test.wantTitles[i] ||
					member.Role != wantRole {
					t.Errorf("committee[%d] = (%q, %q, %q); want (%q, %q, %s)",
						i, member.Role, member.Name, member.Position, test.wantNames[i], test.wantTitles[i], wantRole)
				}
			}
		})
	}
	if validTUG34ProjectCategory("UNKNOWN") {
		t.Fatal("unknown project category should be rejected")
	}
}

func TestTUG34SecondaryStagesReuseSofyanForCommitteeMemberTwo(t *testing.T) {
	for _, stage := range []string{
		"committee_member_1",
		"committee_member_3",
		"committee_member_4",
		"committee_member_5",
	} {
		if !isTUG34SecondaryStage(stage) {
			t.Errorf("isTUG34SecondaryStage(%q) = false; want true", stage)
		}
	}
	for _, stage := range []string{
		"warehouse_head", "committee_member_2", "approval",
		"tug4_inspector", "tug4_recipient", "tug4_approval",
	} {
		if isTUG34SecondaryStage(stage) {
			t.Errorf("isTUG34SecondaryStage(%q) = true; want false", stage)
		}
	}
}

func TestTUG9ApprovalTitleIncludesUnit(t *testing.T) {
	tests := []struct {
		name  string
		title string
		unit  string
		want  string
	}{
		{
			name:  "manager title with unit prefix",
			title: "Manager Unit",
			unit:  "Unit Layanan Banjarmasin",
			want:  "Manager Unit Layanan Banjarmasin",
		},
		{
			name: "default manager title",
			unit: "Banjarmasin",
			want: "Manager Unit Layanan Banjarmasin",
		},
		{
			name:  "preserve complete title",
			title: "Manager Unit Layanan Banjarmasin",
			unit:  "Unit Layanan Banjarmasin",
			want:  "Manager Unit Layanan Banjarmasin",
		},
		{
			name:  "preserve non-manager title",
			title: "Kepala Divisi",
			unit:  "Banjarmasin",
			want:  "Kepala Divisi",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := tug9ApprovalTitle(test.title, test.unit); got != test.want {
				t.Errorf("tug9ApprovalTitle() = %q; want %q", got, test.want)
			}
		})
	}
}

func TestMissingPublicationSignatures(t *testing.T) {
	stringPointer := func(value string) *string { return &value }
	tests := []struct {
		name        string
		transaction model.Transaction
		wantMissing []string
	}{
		{
			name:        "standard workflow requires four signatures",
			transaction: model.Transaction{DocType: "TUG9_PEMAKAIAN"},
			wantMissing: []string{"Pemeriksa", "Penerima", "Verifikasi", "Approval"},
		},
		{
			name:        "legacy TUG8 keeps its existing signature requirements",
			transaction: model.Transaction{DocType: "TUG8_MUTASI_KELUAR"},
			wantMissing: []string{"Pemeriksa", "Penerima", "Verifikasi", "Approval"},
		},
		{
			name: "TUG9 version two requires its four ordered signers",
			transaction: model.Transaction{
				DocType:             "TUG9_PEMAKAIAN",
				Tug9WorkflowVersion: func() *int16 { version := int16(2); return &version }(),
			},
			wantMissing: []string{"Kepala Gudang", "Pemeriksa", "Penerima", "Manager Unit"},
		},
		{
			name: "TUG8 version two requires the TUG9 ordered signers",
			transaction: model.Transaction{
				DocType:             "TUG8_MUTASI_KELUAR",
				Tug8WorkflowVersion: func() *int16 { version := int16(2); return &version }(),
			},
			wantMissing: []string{"Kepala Gudang", "Pemeriksa", "Penerima", "Manager Unit"},
		},
		{
			name: "TUG3/4 version two requires only its three template signers",
			transaction: model.Transaction{
				DocType:             "TUG3_4_PENERIMAAN",
				Tug9WorkflowVersion: func() *int16 { version := int16(2); return &version }(),
			},
			wantMissing: []string{"Kepala Gudang", "Pemeriksa", "Manager Unit"},
		},
		{
			name: "complete TUG3/4 version two does not require a recipient signature",
			transaction: model.Transaction{
				DocType:             "TUG3_4_PENERIMAAN",
				Tug9WorkflowVersion: func() *int16 { version := int16(2); return &version }(),
				SigInspectorURL:     stringPointer("signature://inspector"),
				SigWarehouseHeadURL: stringPointer("signature://warehouse"),
				SigApprovalURL:      stringPointer("signature://approval"),
			},
		},
		{
			name: "complete workflow has no missing signatures",
			transaction: model.Transaction{
				DocType:             "TUG9_PEMAKAIAN",
				Tug9WorkflowVersion: func() *int16 { version := int16(2); return &version }(),
				SigInspectorURL:     stringPointer("signature://inspector"),
				SigRecipientURL:     stringPointer("signature://recipient"),
				SigWarehouseHeadURL: stringPointer("signature://warehouse"),
				SigApprovalURL:      stringPointer("signature://approval"),
			},
		},
		{
			name: "complete TUG8 version two does not require verification signature",
			transaction: model.Transaction{
				DocType:             "TUG8_MUTASI_KELUAR",
				Tug8WorkflowVersion: func() *int16 { version := int16(2); return &version }(),
				SigInspectorURL:     stringPointer("signature://inspector"),
				SigRecipientURL:     stringPointer("signature://recipient"),
				SigWarehouseHeadURL: stringPointer("signature://warehouse"),
				SigApprovalURL:      stringPointer("signature://approval"),
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := missingPublicationSignatures(&test.transaction)
			if strings.Join(got, ",") != strings.Join(test.wantMissing, ",") {
				t.Fatalf("missing signatures = %v; want %v", got, test.wantMissing)
			}
		})
	}
}

func TestIsFinalSignatureStage(t *testing.T) {
	version := int16(2)
	otherVersion := int16(1)
	tests := []struct {
		name  string
		tx    *model.Transaction
		stage string
		want  bool
	}{
		{
			name:  "manager approval is final for version two",
			tx:    &model.Transaction{DocType: "TUG9_PEMAKAIAN", Tug9WorkflowVersion: &version},
			stage: "approval",
			want:  true,
		},
		{
			name:  "recipient is not final",
			tx:    &model.Transaction{DocType: "TUG9_PEMAKAIAN", Tug9WorkflowVersion: &version},
			stage: "recipient",
		},
		{
			name:  "approval is not final for other workflow versions",
			tx:    &model.Transaction{DocType: "TUG9_PEMAKAIAN", Tug9WorkflowVersion: &otherVersion},
			stage: "approval",
		},
		{
			name:  "TUG8 manager approval is final for version two",
			tx:    &model.Transaction{DocType: "TUG8_MUTASI_KELUAR", Tug8WorkflowVersion: &version},
			stage: "approval",
			want:  true,
		},
		{
			name:  "TUG3_4 manager approval is final for version two",
			tx:    &model.Transaction{DocType: "TUG3_4_PENERIMAAN", Tug9WorkflowVersion: &version},
			stage: "approval",
			want:  true,
		},
		{
			name:  "TUG3_4 inspector is not final",
			tx:    &model.Transaction{DocType: "TUG3_4_PENERIMAAN", Tug9WorkflowVersion: &version},
			stage: "inspector",
			want:  false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isFinalSignatureStage(test.tx, test.stage); got != test.want {
				t.Errorf("isFinalSignatureStage() = %t; want %t", got, test.want)
			}
		})
	}
}

func TestBuildTUG9TransactionForm(t *testing.T) {
	docNumber := "TUG9/2026/001"
	work := "Perbaikan mesin"
	request := "REQ-001"
	recipient := "Budi Santoso"
	function := "Pemeliharaan"
	inspector := "Petugas Pemeriksa"
	manager := "Manager Unit"
	warehouseName := "Gudang Utama"
	unitName := "Unit Layanan Banjarmasin"
	approvalSignature := "signatures/approval.png"
	inspectorSignature := "signatures/inspector.png"
	recipientSignature := "signatures/recipient.png"

	tx := &model.Transaction{
		DocType:          "TUG9_PEMAKAIAN",
		DocNumber:        &docNumber,
		TransactionDate:  "2026-11-10",
		WorkName:         &work,
		RequestReference: &request,
		RecipientName:    &recipient,
		FunctionName:     &function,
		InspectorName:    &inspector,
		KnownByName:      &manager,
		SigApprovalURL:   &approvalSignature,
		SigInspectorURL:  &inspectorSignature,
		SigRecipientURL:  &recipientSignature,
		SourceWarehouse:  &model.Warehouse{Name: warehouseName},
		TargetUnit:       &model.OperationalUnit{UnitName: unitName},
		Items: []model.TransactionItem{{
			Quantity:   2,
			UnitPrice:  125,
			TotalPrice: 250,
			Condition:  "BAIK",
			Item: &model.Item{
				ItemCode:      "MAT-001",
				Name:          "Material contoh",
				UnitOfMeasure: "pcs",
			},
		}},
	}

	form, err := buildTUG9TransactionForm(tx, docNumber)
	if err != nil {
		t.Fatalf("gagal membangun data formulir TUG-9: %v", err)
	}
	if form.DocumentNumber != docNumber || form.UnitRegion != warehouseName || form.Unit != unitName {
		t.Errorf("header formulir tidak sesuai: %+v", form)
	}
	if form.Work != work || form.RequestBasis != request || form.Recipient != recipient || form.Function != function {
		t.Errorf("metadata formulir tidak sesuai: %+v", form)
	}
	if form.Date != tx.TransactionDate || form.Total != 250 || len(form.Items) != 1 {
		t.Errorf("total/tanggal/rincian formulir tidak sesuai: %+v", form)
	}
	item := form.Items[0]
	if item.Quantity != 2 || item.Unit != "pcs" || item.Name != "Material contoh" || item.Code != "MAT-001" || item.Amount != 250 || item.Remark != "BAIK" {
		t.Errorf("item formulir tidak sesuai: %+v", item)
	}
	if form.Approval.Name != manager || form.Approval.Title != "Manager Unit Layanan Banjarmasin" ||
		form.Inspector.Name != inspector || form.RecipientSign.Name != recipient {
		t.Errorf("nama penanda tangan tidak sesuai: %+v", form)
	}
	if form.Approval.ImagePath != "" || form.Inspector.ImagePath != "" || form.RecipientSign.ImagePath != "" {
		t.Error("PDF TUG-9 tidak boleh menampilkan gambar tanda tangan")
	}
}

func TestBuildTUG8TransactionFormUsesSourceAndDestinationWarehouses(t *testing.T) {
	docNumber := "002/TUG-8/UPKAL2/PLNND/2026"
	source := "Gudang Utama"
	destination := "Gudang Tujuan"
	request := "REQ-001"
	work := "Perbaikan mesin"
	function := "Pemeliharaan"
	recipient := "Budi Santoso"
	inspector := "Petugas Gudang"
	handedOverBy := "Petugas Penyerah"
	tx := &model.Transaction{
		DocType:          "TUG8_MUTASI_KELUAR",
		TransactionDate:  "2026-11-10",
		RequestReference: &request,
		WorkName:         &work,
		FunctionName:     &function,
		RecipientName:    &recipient,
		InspectorName:    &inspector,
		HandedOverBy:     &handedOverBy,
		SourceWarehouse:  &model.Warehouse{Name: source},
		TargetWarehouse:  &model.Warehouse{Name: destination},
		Items: []model.TransactionItem{{
			Quantity:   2,
			UnitPrice:  125,
			TotalPrice: 250,
			Condition:  "BAIK",
			Item: &model.Item{
				ItemCode:      "MAT-001",
				Name:          "Material contoh",
				UnitOfMeasure: "pcs",
			},
		}},
	}

	form, err := buildTUG8TransactionForm(tx, docNumber)
	if err != nil {
		t.Fatalf("gagal membangun data formulir TUG-8: %v", err)
	}
	if form.DocumentNumber != docNumber || form.SourceWarehouse != source || form.DestinationWarehouse != destination {
		t.Errorf("header formulir tidak sesuai: %+v", form)
	}
	if form.Work != work || form.RequestBasis != request || form.Recipient != recipient || form.Function != function {
		t.Errorf("metadata formulir tidak sesuai: %+v", form)
	}
	if form.Date != tx.TransactionDate || form.Total != 250 || len(form.Items) != 1 {
		t.Errorf("total/tanggal/rincian formulir tidak sesuai: %+v", form)
	}
	if form.Inspector.Name != inspector || form.RecipientSign.Name != recipient {
		t.Errorf("nama penanda tangan tidak sesuai: %+v", form)
	}
}

func TestRenderTUG4TransactionPdf(t *testing.T) {
	docNumber := "001/TUG-4/UPKAL2/PLNND/2026"
	date := "2026-11-18"
	vendorName := "PT. KARYA LISTRIK NUSANTARA"
	whName := "Gudang Barabai"
	contractRef := "SPK-001/PLN/2026"
	inspectorName := "Norman"
	managerName := "Sofyan Hartopo"
	managerTitle := "Team Leader Logistik"

	tx := &model.Transaction{
		DocType:          "TUG3_4_PENERIMAAN",
		TransactionDate:  date,
		DocNumber:        &docNumber,
		RequestReference: &contractRef,
		InspectorName:    &inspectorName,
		KnownByName:      &managerName,
		KnownByTitle:     &managerTitle,
		Vendor:           &model.Vendor{Name: vendorName},
		TargetWarehouse:  &model.Warehouse{Name: whName},
		Items: []model.TransactionItem{
			{
				Quantity:  100,
				UnitPrice: 15000,
				Condition: "BAIK",
				Item: &model.Item{
					ItemCode:      "MTR-001",
					Name:          "Kabel TIC 2x10 mm",
					UnitOfMeasure: "MTR",
				},
			},
		},
	}

	signers := make([]tug9SignatureVerification, 0, 4)
	for _, signer := range []struct {
		stage string
		name  string
		title string
	}{
		{stage: "warehouse_head", name: "Kepala Gudang", title: "PIC Gudang"},
		{stage: "inspector", name: "Pemeriksa", title: "Petugas Pemeriksa"},
		{stage: "recipient", name: "Penerima", title: "Petugas Lapangan"},
		{stage: "approval", name: managerName, title: managerTitle},
	} {
		qr, err := documentverification.GenerateQRCode("https://verify.example.test/verify/" + signer.stage + "-token")
		if err != nil {
			t.Fatalf("GenerateQRCode(%s): %v", signer.stage, err)
		}
		signers = append(signers, tug9SignatureVerification{
			Stage: signer.stage, Name: signer.name, Title: signer.title,
			SignedAt: time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC), QRCode: qr,
		})
	}

	documentQRCode, err := documentverification.GenerateQRCode("https://verify.example.test/verify/tug4-document-token")
	if err != nil {
		t.Fatalf("GenerateQRCode(TUG-4): %v", err)
	}
	pdfBytes, err := renderTUG4TransactionPdf(context.Background(), tx, docNumber, signers, documentQRCode)
	if err != nil {
		t.Fatalf("renderTUG4TransactionPdf gagal: %v", err)
	}
	if len(pdfBytes) == 0 {
		t.Fatalf("hasil PDF TUG-4 kosong")
	}
	if imageCount := bytes.Count(pdfBytes, []byte("/Subtype/Image")); imageCount < 7 {
		t.Fatalf("PDF TUG-4 tidak menyertakan QR dokumen dan empat QR tanda tangan: hanya %d gambar", imageCount)
	}
}
