package model

import (
	"time"

	"github.com/google/uuid"
)

type Warehouse struct {
	ID        uuid.UUID  `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()" json:"id"`
	Code      string     `gorm:"type:varchar;unique" json:"code"`
	Name      string     `gorm:"type:varchar" json:"name"`
	Type      string     `gorm:"type:warehouse_type" json:"type"`
	ParentID  *uuid.UUID `gorm:"type:uuid" json:"parent_id,omitempty"`
	IsActive  bool       `gorm:"type:bool;default:true" json:"is_active"`
	CreatedAt time.Time  `gorm:"type:timestamptz;default:now()" json:"created_at"`
	UpdatedAt time.Time  `gorm:"type:timestamptz;default:now()" json:"updated_at"`

	Locations []WarehouseLocation `gorm:"foreignKey:WarehouseID" json:"warehouse_locations,omitempty"`
}

func (Warehouse) TableName() string { return "warehouses" }

type WarehouseLocation struct {
	ID                   uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()" json:"id"`
	WarehouseID          uuid.UUID `gorm:"type:uuid" json:"warehouse_id"`
	Latitude             float64   `gorm:"type:numeric" json:"latitude"`
	Longitude            float64   `gorm:"type:numeric" json:"longitude"`
	GeofenceRadiusMeters float64   `gorm:"type:numeric" json:"geofence_radius_meters"`
	AddressNotes         *string   `gorm:"type:text" json:"address_notes,omitempty"`
	CreatedAt            time.Time `gorm:"type:timestamptz;default:now()" json:"created_at"`
}

func (WarehouseLocation) TableName() string { return "warehouse_locations" }

type Role struct {
	ID          int     `gorm:"primaryKey" json:"id"`
	RoleKey     string  `gorm:"type:varchar;unique" json:"role_key"`
	Name        string  `gorm:"type:varchar" json:"name"`
	Permissions *string `gorm:"type:jsonb" json:"permissions,omitempty"`
	Description *string `gorm:"type:text" json:"description,omitempty"`
}

func (Role) TableName() string { return "roles" }

type User struct {
	ID                    uuid.UUID  `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()" json:"id"`
	Username              string     `gorm:"type:varchar;unique" json:"username"`
	PasswordHash          *string    `gorm:"type:text" json:"-"`
	FullName              string     `gorm:"type:varchar" json:"full_name"`
	PhoneNumber           *string    `gorm:"type:varchar" json:"phone_number,omitempty"`
	RoleID                int        `gorm:"type:int4" json:"role_id"`
	PrimaryWarehouseID    *uuid.UUID `gorm:"type:uuid" json:"primary_warehouse_id,omitempty"`
	GlobalWarehouseAccess bool       `gorm:"type:bool;default:false" json:"global_warehouse_access"`
	IsActive              bool       `gorm:"type:bool;default:true" json:"is_active"`
	CreatedAt             time.Time  `gorm:"type:timestamptz;default:now()" json:"created_at"`
	UpdatedAt             time.Time  `gorm:"type:timestamptz;default:now()" json:"updated_at"`
	MustChangePassword    bool       `gorm:"type:bool;default:false" json:"must_change_password"`

	Role      *Role      `gorm:"foreignKey:RoleID" json:"roles,omitempty"`
	Warehouse *Warehouse `gorm:"foreignKey:PrimaryWarehouseID" json:"warehouse,omitempty"`
}

func (User) TableName() string { return "users" }

type ItemCategory struct {
	ID   int    `gorm:"primaryKey" json:"id"`
	Name string `gorm:"type:varchar;unique" json:"name"`
}

func (ItemCategory) TableName() string { return "item_categories" }

type Item struct {
	ID                uuid.UUID     `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()" json:"id"`
	ItemCode          string        `gorm:"type:varchar;unique" json:"item_code"`
	Name              string        `gorm:"type:varchar" json:"name"`
	CategoryID        *int          `gorm:"type:int4" json:"category_id,omitempty"`
	UnitOfMeasure     string        `gorm:"type:varchar" json:"unit_of_measure"`
	Barcode           *string       `gorm:"type:varchar" json:"barcode,omitempty"`
	ItemGroup         *string       `gorm:"type:varchar" json:"item_group,omitempty"`
	Manufacturer      *string       `gorm:"type:varchar" json:"manufacturer,omitempty"`
	StandardPrice     float64       `gorm:"type:numeric" json:"standard_price"`
	LastEvalPrice     float64       `gorm:"type:numeric" json:"last_eval_price"`
	LastPurchasePrice float64       `gorm:"type:numeric" json:"last_purchase_price"`
	QrCodeURL         *string       `gorm:"type:text" json:"qr_code_url,omitempty"`
	PhotoURL          *string       `gorm:"type:text" json:"photo_url,omitempty"`
	IsActive          bool          `gorm:"type:bool;default:true" json:"is_active"`
	CreatedAt         time.Time     `gorm:"type:timestamptz;default:now()" json:"created_at"`
	UpdatedAt         time.Time     `gorm:"type:timestamptz;default:now()" json:"updated_at"`
	Category          *ItemCategory `gorm:"foreignKey:CategoryID" json:"item_categories,omitempty"`
}

func (Item) TableName() string { return "items" }

type Inventory struct {
	ID                 uuid.UUID  `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()" json:"id"`
	WarehouseID        uuid.UUID  `gorm:"type:uuid" json:"warehouse_id"`
	ItemID             uuid.UUID  `gorm:"type:uuid" json:"item_id"`
	InitialStock       float64    `gorm:"type:numeric" json:"initial_stock"`
	CurrentStock       float64    `gorm:"type:numeric" json:"current_stock"`
	PhysicalStock      float64    `gorm:"type:numeric" json:"physical_stock"`
	VarianceStock      float64    `gorm:"type:numeric" json:"variance_stock"`
	SafetyStock        float64    `gorm:"type:numeric" json:"safety_stock"`
	AvgMonthlyUsage    float64    `gorm:"type:numeric" json:"avg_monthly_usage"`
	ProcurementRequest float64    `gorm:"type:numeric" json:"procurement_request"`
	Notes              *string    `gorm:"type:text" json:"notes,omitempty"`
	LastUpdated        time.Time  `gorm:"type:timestamptz" json:"last_updated"`
	Warehouse          *Warehouse `gorm:"foreignKey:WarehouseID" json:"warehouses,omitempty"`
	Item               *Item      `gorm:"foreignKey:ItemID" json:"items,omitempty"`
}

func (Inventory) TableName() string { return "inventories" }

type Vendor struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()" json:"id"`
	Name      string    `gorm:"type:varchar;unique" json:"name"`
	Address   *string   `gorm:"type:text" json:"address,omitempty"`
	Phone     *string   `gorm:"type:varchar" json:"phone,omitempty"`
	Email     *string   `gorm:"type:varchar" json:"email,omitempty"`
	IsActive  bool      `gorm:"type:bool;default:true" json:"is_active"`
	CreatedAt time.Time `gorm:"type:timestamptz;default:now()" json:"created_at"`
}

func (Vendor) TableName() string { return "vendors" }

type OperationalUnit struct {
	ID           uuid.UUID  `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()" json:"id"`
	WarehouseID  *uuid.UUID `gorm:"type:uuid" json:"warehouse_id,omitempty"`
	UnitName     string     `gorm:"type:varchar" json:"unit_name"`
	JobType      *string    `gorm:"type:varchar" json:"job_type,omitempty"`
	FunctionName *string    `gorm:"type:varchar" json:"function_name,omitempty"`
	IsActive     bool       `gorm:"type:bool;default:true" json:"is_active"`
	CreatedAt    time.Time  `gorm:"type:timestamptz;default:now()" json:"created_at"`

	Warehouse *Warehouse `gorm:"foreignKey:WarehouseID" json:"warehouse,omitempty"`
}

func (OperationalUnit) TableName() string { return "operational_units" }

type WarehouseOfficer struct {
	ID               uuid.UUID  `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()" json:"id"`
	WarehouseID      uuid.UUID  `gorm:"type:uuid" json:"warehouse_id"`
	OfficerName      string     `gorm:"type:varchar" json:"officer_name"`
	RoleTitle        *string    `gorm:"type:varchar" json:"role_title,omitempty"`
	PositionType     *string    `gorm:"type:varchar" json:"position_type,omitempty"`
	PhoneNumber      *string    `gorm:"type:varchar" json:"phone_number,omitempty"`
	WagGroup         *string    `gorm:"type:varchar" json:"wag_group,omitempty"`
	FunctionCategory *string    `gorm:"type:varchar" json:"function_category,omitempty"`
	RoleRank         *string    `gorm:"type:varchar" json:"role_rank,omitempty"`
	IsActive         bool       `gorm:"type:bool;default:true" json:"is_active"`
	UserID           *uuid.UUID `gorm:"type:uuid" json:"user_id,omitempty"`

	Warehouse *Warehouse `gorm:"foreignKey:WarehouseID" json:"warehouse,omitempty"`
}

func (WarehouseOfficer) TableName() string { return "warehouse_officers" }

type Contract struct {
	ID               uuid.UUID  `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()" json:"id"`
	ContractNumber   string     `gorm:"type:varchar;unique" json:"contract_number"`
	ContractType     string     `gorm:"type:contract_type" json:"contract_type"`
	VendorID         *uuid.UUID `gorm:"type:uuid" json:"vendor_id,omitempty"`
	WarehouseID      *uuid.UUID `gorm:"type:uuid" json:"warehouse_id,omitempty"`
	Division         *string    `gorm:"type:varchar" json:"division,omitempty"`
	ContractCategory *string    `gorm:"type:varchar" json:"contract_category,omitempty"`
	JobDescription   *string    `gorm:"type:text" json:"job_description,omitempty"`
	ContractDate     *string    `gorm:"type:date" json:"contract_date,omitempty"`
	Status           *string    `gorm:"type:varchar" json:"status,omitempty"`
	TotalAmount      float64    `gorm:"type:numeric" json:"total_amount"`
	CreatedAt        time.Time  `gorm:"type:timestamptz;default:now()" json:"created_at"`
	Vendor           *Vendor    `gorm:"foreignKey:VendorID" json:"vendors,omitempty"`
}

func (Contract) TableName() string { return "contracts" }
