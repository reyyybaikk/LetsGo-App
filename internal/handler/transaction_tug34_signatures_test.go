package handler

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNextTUG34TUG4SigningStage(t *testing.T) {
	tests := []struct {
		name     string
		signed   []string
		reused   []string
		wantNext string
	}{
		{name: "starts with member one", wantNext: "committee_member_1"},
		{
			name:     "member three follows member one",
			signed:   []string{"committee_member_1"},
			wantNext: "committee_member_3",
		},
		{
			name:     "member four follows inspector who reused member three",
			signed:   []string{"committee_member_1"},
			reused:   []string{"committee_member_3"},
			wantNext: "committee_member_4",
		},
		{
			name: "member four follows member three",
			signed: []string{
				"committee_member_1", "committee_member_3",
			},
			wantNext: "committee_member_4",
		},
		{
			name: "member five follows member four",
			signed: []string{
				"committee_member_1", "committee_member_3", "committee_member_4",
			},
			wantNext: "committee_member_5",
		},
		{
			name:   "complete workflow has no next signer",
			signed: []string{"committee_member_1", "committee_member_3", "committee_member_4", "committee_member_5"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			signatures := make(map[string]tug34SecondarySignature, len(test.signed))
			for _, stage := range test.signed {
				signatures[stage] = tug34SecondarySignature{Stage: stage}
			}
			reused := make(map[string]tug34SecondarySignature, len(test.reused))
			for _, stage := range test.reused {
				reused[stage] = tug34SecondarySignature{Stage: stage}
			}
			required := requiredTUG34TUG4MemberStages(reused)
			if got := nextTUG34TUG4SigningStage(required, signatures); got != test.wantNext {
				t.Fatalf("nextTUG34TUG4SigningStage() = %q; want %q", got, test.wantNext)
			}
		})
	}
}

func TestTUG34CommitteeStageForSigner(t *testing.T) {
	committee, err := tug34CommitteeForProject("DISTRIBUSI")
	if err != nil {
		t.Fatalf("tug34CommitteeForProject() error = %v", err)
	}

	if got := tug34CommitteeStageForSigner(committee, "SUHARJI"); got != "committee_member_3" {
		t.Fatalf("TUG-3 inspector stage = %q; want committee_member_3", got)
	}
	if got := tug34CommitteeStageForSigner(committee, "Sofyan Hartopo"); got != "" {
		t.Fatalf("Anggota 2 should keep the warehouse-head signature, got %q", got)
	}
	if got := tug34CommitteeStageForSigner(committee, "Unknown"); got != "" {
		t.Fatalf("unknown inspector should not reuse a committee stage, got %q", got)
	}
}

func TestTUG34ReusesInspectorAndManagerSignaturesForCommitteeMembers(t *testing.T) {
	committee, err := tug34CommitteeForProject("GI_GP")
	if err != nil {
		t.Fatalf("tug34CommitteeForProject() error = %v", err)
	}
	inspectorID := uuid.New()
	managerID := uuid.New()
	signedAt := time.Now().UTC()
	reused := reusedTUG34CommitteeSignatures(committee, map[string]tug34CoreSignerSnapshot{
		"inspector": {
			ActorID: &inspectorID, Name: "Septiana Dewi Lestari",
			Title: "TL Keuangan & Administrasi", SignedAt: signedAt,
		},
		"approval": {
			ActorID: &managerID, Name: "ALBAR MA'RIFAT",
			Title: "Asman Operasi Distribusi", SignedAt: signedAt,
		},
	})

	if reused["committee_member_1"].ReuseSourceStage != "approval" {
		t.Fatalf("Anggota 1 reuse source = %q; want approval", reused["committee_member_1"].ReuseSourceStage)
	}
	if reused["committee_member_3"].ReuseSourceStage != "inspector" {
		t.Fatalf("Anggota 3 reuse source = %q; want inspector", reused["committee_member_3"].ReuseSourceStage)
	}
	required := requiredTUG34TUG4MemberStages(reused)
	if len(required) != 2 || required[0] != "committee_member_4" || required[1] != "committee_member_5" {
		t.Fatalf("required TUG-4 stages = %v; want members 4 and 5", required)
	}
}

func TestTUG34DoesNotReuseRecipientSignatureForCommitteeMember(t *testing.T) {
	committee, err := tug34CommitteeForProject("DISTRIBUSI")
	if err != nil {
		t.Fatalf("tug34CommitteeForProject() error = %v", err)
	}
	recipientID := uuid.New()
	reused := reusedTUG34CommitteeSignatures(committee, map[string]tug34CoreSignerSnapshot{
		"recipient": {
			ActorID: &recipientID, Name: "NORMAN", Title: "PIC Gudang",
			SignedAt: time.Now().UTC(),
		},
	})

	if _, exists := reused["committee_member_4"]; exists {
		t.Fatal("TUG-4 Anggota 4 must not reuse a TUG-3 recipient signature")
	}
	required := requiredTUG34TUG4MemberStages(reused)
	if len(required) != 4 || required[0] != "committee_member_1" ||
		required[1] != "committee_member_3" || required[2] != "committee_member_4" ||
		required[3] != "committee_member_5" {
		t.Fatalf("required TUG-4 stages = %v; want members 1, 3, 4, and 5", required)
	}
}
