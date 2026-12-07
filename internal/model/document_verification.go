package model

import (
	"time"

	"github.com/google/uuid"
)

type DocumentVerification struct {
	ID               uuid.UUID  `gorm:"column:id;type:uuid;primaryKey;default:gen_random_uuid()"`
	TransactionID    uuid.UUID  `gorm:"column:transaction_id;type:uuid;not null"`
	DocumentKind     string     `gorm:"column:document_kind;type:text;not null"`
	DocumentVersion  int        `gorm:"column:document_version;not null"`
	DocType          string     `gorm:"column:doc_type;type:text;not null"`
	DocNumber        string     `gorm:"column:doc_number;type:text;not null"`
	TokenHash        string     `gorm:"column:token_hash;type:char(64);not null"`
	DocumentSHA256   string     `gorm:"column:document_sha256;type:char(64);not null"`
	PDFReference     string     `gorm:"column:pdf_reference;type:text;not null"`
	SignerSnapshot   string     `gorm:"column:signer_snapshot;type:jsonb;not null"`
	IssuedBy         *uuid.UUID `gorm:"column:issued_by;type:uuid"`
	IssuedAt         time.Time  `gorm:"column:issued_at;type:timestamptz;not null"`
	Status           string     `gorm:"column:status;type:text;not null"`
	RevokedAt        *time.Time `gorm:"column:revoked_at;type:timestamptz"`
	RevokedBy        *uuid.UUID `gorm:"column:revoked_by;type:uuid"`
	RevocationReason *string    `gorm:"column:revocation_reason;type:text"`
	CreatedAt        time.Time  `gorm:"column:created_at;type:timestamptz;not null"`
}

func (DocumentVerification) TableName() string { return "document_verifications" }
