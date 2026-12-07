package model

import (
	"time"

	"github.com/google/uuid"
)

type DocumentSignatureVerification struct {
	ID                     uuid.UUID  `gorm:"column:id;type:uuid;primaryKey;default:gen_random_uuid()"`
	DocumentVerificationID uuid.UUID  `gorm:"column:document_verification_id;type:uuid;not null"`
	Stage                  string     `gorm:"column:stage;type:text;not null"`
	ActorID                *uuid.UUID `gorm:"column:actor_id;type:uuid"`
	SignerName             string     `gorm:"column:signer_name;type:text;not null"`
	SignerTitle            string     `gorm:"column:signer_title;type:text;not null"`
	SignedAt               time.Time  `gorm:"column:signed_at;type:timestamptz;not null"`
	TokenHash              string     `gorm:"column:token_hash;type:char(64);not null"`
	Status                 string     `gorm:"column:status;type:text;not null"`
	CreatedAt              time.Time  `gorm:"column:created_at;type:timestamptz;not null"`
}

func (DocumentSignatureVerification) TableName() string {
	return "document_signature_verifications"
}
