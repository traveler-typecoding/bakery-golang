// Package inventory is the API for the inventory master data: suppliers,
// units of measure, item categories, items, and which suppliers supply
// which items (inventory.supplier_items). Each route needs its own
// permission, e.g. units.read or items.update; super admins pass every check.
//
// Tables: inventory.suppliers, inventory.units, inventory.item_categories,
// inventory.items, inventory.supplier_items. Recipes, stock movements and sales refer to items, so an
// item (or a unit or category used by items) can't be deleted once used;
// make it inactive instead.
//
// Decimal columns (to_base, selling_price, reorder_level) are JSON strings in
// responses, e.g. "1000.000000", so no precision is lost on the way. Requests
// may send them as strings or numbers.
package inventory

import (
	"fmt"
	"time"
)

// Supplier is a company the bakery buys from. Phone, email and address are
// the company's; ContactName and ContactPhone are its one PIC (person in
// charge). Optional fields are "" when not set.
type Supplier struct {
	ID           int64  `json:"id"`
	Code         string `json:"code"` // e.g. "TPG", upper case
	Name         string `json:"name"`
	Phone        string `json:"phone"`
	Email        string `json:"email"`
	Address      string `json:"address"`
	ContactName  string `json:"contact_name"`
	ContactPhone string `json:"contact_phone"`
	Notes        string `json:"notes"`
	IsActive     bool   `json:"is_active"`
}

// SupplierInput is the editable data of a supplier.
type SupplierInput struct {
	Code         string
	Name         string
	Phone        string
	Email        string
	Address      string
	ContactName  string
	ContactPhone string
	Notes        string
	IsActive     bool
}

// The dimensions in inventory.units.dimension. Units only convert within
// their dimension; each has a base unit with to_base 1 (g, ml, pcs).
var Dimensions = []string{"mass", "volume", "count"}

// Unit is a unit of measure, e.g. code "kg", dimension "mass", to_base
// "1000.000000" (1 kg = 1000 g).
type Unit struct {
	ID        int64  `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Dimension string `json:"dimension"`
	ToBase    string `json:"to_base"` // decimal
	IsActive  bool   `json:"is_active"`
	ItemCount int    `json:"item_count"` // items with this base unit
}

// UnitInput is the editable data of a unit. ToBase is a checked decimal string.
type UnitInput struct {
	Code      string
	Name      string
	Dimension string
	ToBase    string
	IsActive  bool
}

// Category groups items, e.g. code "BRD", name "Bread".
type Category struct {
	ID        int64  `json:"id"`
	Code      string `json:"code"` // upper case
	Name      string `json:"name"`
	IsActive  bool   `json:"is_active"`
	ItemCount int    `json:"item_count"`
}

// CategoryInput is the editable data of a category.
type CategoryInput struct {
	Code     string
	Name     string
	IsActive bool
}

// The item types in inventory.items.item_type.
var ItemTypes = []string{"raw_material", "semi_finished", "finished_good", "packaging"}

// Item is anything stocked or sold. Stock is counted in its base unit.
type Item struct {
	ID            int64     `json:"id"`
	SKU           string    `json:"sku"` // upper case
	Name          string    `json:"name"`
	ItemType      string    `json:"item_type"`
	CategoryID    *int64    `json:"category_id"`   // null when none
	CategoryName  string    `json:"category_name"` // "" when none
	BaseUnitID    int64     `json:"base_unit_id"`
	BaseUnitCode  string    `json:"base_unit_code"`
	BaseUnitName  string    `json:"base_unit_name"`
	IsSellable    bool      `json:"is_sellable"`
	SellingPrice  *string   `json:"selling_price"`   // decimal, null when not set
	TaxRateCode   string    `json:"tax_rate_code"`   // "" when not set
	ShelfLifeDays *int      `json:"shelf_life_days"` // null when not set
	ReorderLevel  *string   `json:"reorder_level"`   // decimal in the base unit, null when not set
	IsActive      bool      `json:"is_active"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// ItemDetail is one item with whether anything refers to it yet.
type ItemDetail struct {
	Item
	// InUse: stock movements, recipes or sale lines refer to the item, so its
	// base unit can't change and it can't be deleted.
	InUse bool `json:"in_use"`
}

// ItemInput is the editable data of an item. Decimals are checked strings.
type ItemInput struct {
	SKU           string
	Name          string
	ItemType      string
	CategoryID    *int64
	BaseUnitID    int64
	IsSellable    bool
	SellingPrice  *string
	TaxRateCode   string
	ShelfLifeDays *int
	ReorderLevel  *string
	IsActive      bool
}

// ItemOptions are the choices for an item's unit, category and suppliers, so
// the item pages need only items.* permissions. Inactive ones are included
// (an item may still use one) and marked.
type ItemOptions struct {
	Units      []UnitOption     `json:"units"`
	Categories []CategoryOption `json:"categories"`
	Suppliers  []SupplierOption `json:"suppliers"`
}

type UnitOption struct {
	ID        int64  `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Dimension string `json:"dimension"`
	IsActive  bool   `json:"is_active"`
}

type CategoryOption struct {
	ID       int64  `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	IsActive bool   `json:"is_active"`
}

type SupplierOption struct {
	ID       int64  `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	IsActive bool   `json:"is_active"`
}

// SupplierLink is one supplier the bakery can buy an item from
// (inventory.supplier_items), as listed on the item.
type SupplierLink struct {
	ID             int64     `json:"id"`
	SupplierID     int64     `json:"supplier_id"`
	SupplierCode   string    `json:"supplier_code"`
	SupplierName   string    `json:"supplier_name"`
	SupplierActive bool      `json:"supplier_is_active"`
	SupplierSKU    string    `json:"supplier_sku"` // the supplier's own code for the item; "" when not set
	IsPreferred    bool      `json:"is_preferred"` // the item's main supplier
	Note           string    `json:"note"`         // "" when not set
	CreatedAt      time.Time `json:"created_at"`
}

// SupplierLinkInput is the editable data of a link. SupplierID is only used
// when adding: to switch suppliers, remove the link and add another.
type SupplierLinkInput struct {
	SupplierID  int64
	SupplierSKU string
	IsPreferred bool
	Note        string
}

// SuppliedItem is one item a supplier is linked to, as listed on the supplier.
type SuppliedItem struct {
	LinkID      int64  `json:"link_id"`
	ItemID      int64  `json:"item_id"`
	SKU         string `json:"sku"`
	Name        string `json:"name"`
	ItemActive  bool   `json:"item_is_active"`
	SupplierSKU string `json:"supplier_sku"`
	IsPreferred bool   `json:"is_preferred"`
}

// Kind says which HTTP status an Error becomes.
type Kind int

const (
	KindInvalid  Kind = iota + 1 // 400
	KindNotFound                 // 404
	KindConflict                 // 409
)

// Error is a problem the client can fix. Its message is shown to the client.
type Error struct {
	Kind    Kind
	Message string
}

func (e *Error) Error() string { return e.Message }

func invalid(format string, args ...any) error {
	return &Error{Kind: KindInvalid, Message: fmt.Sprintf(format, args...)}
}

func notFound(what string) error {
	return &Error{Kind: KindNotFound, Message: what + " not found"}
}

func conflict(format string, args ...any) error {
	return &Error{Kind: KindConflict, Message: fmt.Sprintf(format, args...)}
}
