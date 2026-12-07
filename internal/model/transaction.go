package model

import (
	"time"

	"github.com/google/uuid"
)

// Transaction merepresentasikan tabel `transactions`.
// Seluruh kolom yang dipakai frontend Android wajib ada di sini agar ikut
// terkirim pada respons detail (sebelumnya banyak kolom tidak didefinisikan
// sehingga tidak pernah ter-SELECT).
type Transaction struct {
	ID              uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()" json:"id"`
	DocNumber       *string   `gorm:"type:varchar" json:"doc_number,omitempty"`
	DocType         string    `gorm:"type:transaction_doc_type" json:"doc_type"`
	TransactionDate string    `gorm:"type:date" json:"transaction_date"`
	MonthPeriod     *string   `gorm:"type:varchar" json:"month_period,omitempty"`

	// Relasi gudang & unit
	SourceWarehouseID *uuid.UUID `gorm:"type:uuid" json:"source_warehouse_id,omitempty"`
	TargetWarehouseID *uuid.UUID `gorm:"type:uuid" json:"target_warehouse_id,omitempty"`
	TargetUnitID      *uuid.UUID `gorm:"type:uuid" json:"target_unit_id,omitempty"`
	FleetTeam         *string    `gorm:"type:varchar" json:"fleet_team,omitempty"`

	// Relasi mitra & kontrak
	VendorID         *uuid.UUID `gorm:"type:uuid" json:"vendor_id,omitempty"`
	ContractID       *uuid.UUID `gorm:"type:uuid" json:"contract_id,omitempty"`
	RequestReference *string    `gorm:"type:varchar" json:"request_reference,omitempty"`

	// Detail pelaksanaan
	WorkName        *string `gorm:"type:varchar" json:"work_name,omitempty"`
	FunctionName    *string `gorm:"type:varchar" json:"function_name,omitempty"`
	ProjectCategory *string `gorm:"type:text" json:"project_category,omitempty"`

	// Aktor
	SubmittedBy    *uuid.UUID `gorm:"type:uuid" json:"submitted_by,omitempty"`
	HandedOverBy   *string    `gorm:"type:varchar" json:"handed_over_by,omitempty"`
	RecipientName  *string    `gorm:"type:varchar" json:"recipient_name,omitempty"`
	RecipientPhone *string    `gorm:"type:varchar" json:"recipient_phone,omitempty"`
	InspectorName  *string    `gorm:"type:varchar" json:"inspector_name,omitempty"`
	KnownByName    *string    `gorm:"type:varchar" json:"known_by_name,omitempty"`
	KnownByTitle   *string    `gorm:"type:varchar" json:"known_by_title,omitempty"`

	// Tanda tangan digital (menyimpan referensi, bukan path langsung)
	SigInspectorURL     *string `gorm:"type:text" json:"sig_inspector_url,omitempty"`
	SigRecipientURL     *string `gorm:"type:text" json:"sig_recipient_url,omitempty"`
	SigWarehouseHeadURL *string `gorm:"type:text" json:"sig_warehouse_head_url,omitempty"`
	SigVerificationURL  *string `gorm:"type:text" json:"sig_verification_url,omitempty"`
	SigApprovalURL      *string `gorm:"type:text" json:"sig_approval_url,omitempty"`

	// Alur tanda tangan TUG-9 versi 2.
	Tug9WorkflowVersion *int16  `gorm:"type:smallint" json:"tug9_workflow_version,omitempty"`
	Tug9WorkflowStage   *string `gorm:"type:text" json:"tug9_workflow_stage,omitempty"`
	// Alur tanda tangan TUG-8 versi 2.
	Tug8WorkflowVersion *int16  `gorm:"type:smallint" json:"tug8_workflow_version,omitempty"`
	Tug8WorkflowStage   *string `gorm:"type:text" json:"tug8_workflow_stage,omitempty"`

	CommitteeMembers *string `gorm:"type:jsonb" json:"committee_members,omitempty"`

	// Lampiran
	PhotoItemURL          *string    `gorm:"type:text" json:"photo_item_url,omitempty"`
	PhotoDeliveryOrderURL *string    `gorm:"type:text" json:"photo_delivery_order_url,omitempty"`
	PdfTug3URL            *string    `gorm:"type:text" json:"pdf_tug3_url,omitempty"`
	PdfTugDocURL          *string    `gorm:"type:text" json:"pdf_tug_doc_url,omitempty"`
	WaNotificationStatus  *string    `gorm:"type:varchar" json:"wa_notification_status,omitempty"`
	WaLastSentAt          *time.Time `gorm:"type:timestamptz" json:"wa_last_sent_at,omitempty"`

	// Status & koreksi
	Status                 string     `gorm:"type:transaction_status;default:'DRAFT'" json:"status"`
	RequiresPublication    bool       `gorm:"type:bool;default:false" json:"requires_publication"`
	TUG34StockPostedAt     *time.Time `gorm:"type:timestamptz" json:"tug34_stock_posted_at,omitempty"`
	CorrectionResumeStatus *string    `gorm:"type:transaction_status" json:"correction_resume_status,omitempty"`
	CorrectionStage        *string    `gorm:"type:text" json:"correction_stage,omitempty"`

	Notes     *string   `gorm:"type:text" json:"notes,omitempty"`
	CreatedAt time.Time `gorm:"type:timestamptz;default:now()" json:"created_at"`
	UpdatedAt time.Time `gorm:"type:timestamptz;default:now()" json:"updated_at"`

	// Asosiasi
	Items           []TransactionItem       `gorm:"foreignKey:TransactionID" json:"transaction_items,omitempty"`
	AuditEvents     []TransactionAuditEvent `gorm:"foreignKey:TransactionID" json:"transaction_audit_events,omitempty"`
	SourceWarehouse *Warehouse              `gorm:"foreignKey:SourceWarehouseID" json:"source_warehouse,omitempty"`
	TargetWarehouse *Warehouse              `gorm:"foreignKey:TargetWarehouseID" json:"target_warehouse,omitempty"`
	TargetUnit      *OperationalUnit        `gorm:"foreignKey:TargetUnitID" json:"operational_units,omitempty"`
	Vendor          *Vendor                 `gorm:"foreignKey:VendorID" json:"vendors,omitempty"`
	Contract        *Contract               `gorm:"foreignKey:ContractID" json:"contracts,omitempty"`
}

func (Transaction) TableName() string { return "transactions" }

type TransactionItem struct {
	ID            uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()" json:"id"`
	TransactionID uuid.UUID `gorm:"type:uuid" json:"transaction_id"`
	ItemID        uuid.UUID `gorm:"type:uuid" json:"item_id"`
	ItemIndex     int       `gorm:"type:int4;default:1" json:"item_index"`
	Quantity      float64   `gorm:"type:numeric" json:"quantity"`
	UnitPrice     float64   `gorm:"type:numeric" json:"unit_price"`
	TotalPrice    float64   `gorm:"->;type:numeric" json:"total_price"`
	Condition     string    `gorm:"type:item_condition;default:'BAIK'" json:"condition"`
	Remarks       *string   `gorm:"type:text" json:"remarks,omitempty"`
	ItemPhotoURL  *string   `gorm:"type:text" json:"item_photo_url,omitempty"`
	CreatedAt     time.Time `gorm:"type:timestamptz;default:now()" json:"created_at"`

	Item *Item `gorm:"foreignKey:ItemID" json:"items,omitempty"`
}

func (TransactionItem) TableName() string { return "transaction_items" }

// AuditActor adalah proyeksi ringkas tabel `users` untuk kebutuhan audit trail.
// Frontend hanya memakai `actor.full_name`.
type AuditActor struct {
	ID       uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	FullName string    `gorm:"type:varchar" json:"full_name"`
}

func (AuditActor) TableName() string { return "users" }

type TransactionAuditEvent struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()" json:"id"`
	TransactionID  uuid.UUID  `gorm:"type:uuid" json:"transaction_id"`
	ActorID        *uuid.UUID `gorm:"type:uuid" json:"actor_id,omitempty"`
	EventType      string     `gorm:"type:varchar" json:"event_type"`
	Reason         *string    `gorm:"type:text" json:"reason,omitempty"`
	PreviousValues *string    `gorm:"type:jsonb" json:"previous_values,omitempty"`
	NewValues      *string    `gorm:"type:jsonb" json:"new_values,omitempty"`
	CreatedAt      time.Time  `gorm:"type:timestamptz;default:now()" json:"created_at"`

	Actor *AuditActor `gorm:"foreignKey:ActorID" json:"actor,omitempty"`
}

func (TransactionAuditEvent) TableName() string { return "transaction_audit_events" }

type StockOpname struct {
	ID           uuid.UUID         `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()" json:"id"`
	OpnameNumber string            `gorm:"type:varchar;unique" json:"opname_number"`
	WarehouseID  uuid.UUID         `gorm:"type:uuid" json:"warehouse_id"`
	OpnameDate   string            `gorm:"type:date" json:"opname_date"`
	AuditorID    *uuid.UUID        `gorm:"type:uuid" json:"auditor_id,omitempty"`
	AuditorName  *string           `gorm:"type:varchar" json:"auditor_name,omitempty"`
	Status       string            `gorm:"type:varchar;default:'DRAFT'" json:"status"`
	Notes        *string           `gorm:"type:text" json:"notes,omitempty"`
	CreatedAt    time.Time         `gorm:"type:timestamptz;default:now()" json:"created_at"`
	UpdatedAt    time.Time         `gorm:"type:timestamptz;default:now()" json:"updated_at"`
	Warehouse    *Warehouse        `gorm:"foreignKey:WarehouseID" json:"warehouses,omitempty"`
	Items        []StockOpnameItem `gorm:"foreignKey:StockOpnameID" json:"stock_opname_items,omitempty"`
}

func (StockOpname) TableName() string { return "stock_opnames" }

type StockOpnameItem struct {
	ID               uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()" json:"id"`
	StockOpnameID    uuid.UUID `gorm:"type:uuid" json:"stock_opname_id"`
	ItemID           uuid.UUID `gorm:"type:uuid" json:"item_id"`
	SystemQty        float64   `gorm:"type:numeric" json:"system_qty"`
	PhysicalQty      float64   `gorm:"type:numeric" json:"physical_qty"`
	VarianceQty      float64   `gorm:"->;type:numeric" json:"variance_qty"`
	Notes            *string   `gorm:"type:text" json:"notes,omitempty"`
	PhotoEvidenceURL *string   `gorm:"type:text" json:"photo_evidence_url,omitempty"`

	Item *Item `gorm:"foreignKey:ItemID" json:"items,omitempty"`
}

func (StockOpnameItem) TableName() string { return "stock_opname_items" }
