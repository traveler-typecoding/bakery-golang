package inventory

import (
	"context"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxNameLen        = 100
	maxAddressLen     = 500
	maxEmailLen       = 254
	maxNotesLen       = 1000
	maxLinkNoteLen    = 500
	maxSupplierSKULen = 50
	maxTaxCodeLen     = 20
	minShelfLifeDays  = 1
	maxShelfLifeDays  = 3650 // 10 years
)

// shortCode is the rule for category and supplier codes, like outlet codes:
// 2 to 20 upper-case letters, digits, dashes or underscores, starting with a
// letter or digit, e.g. "BRD" or "TPG". Input is upper-cased first.
var shortCode = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{1,19}$`)

const shortCodeHint = "code must be 2 to 20 letters, digits, dashes or underscores, starting with a letter or digit"

// unitCode: 1 to 20 lowercase letters, digits or underscores, starting with a
// letter, e.g. "g", "kg", "pcs", "tray_12". Input is lower-cased first, so
// "KG" and "kg" can't become two units.
var unitCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,19}$`)

// sku: 2 to 40 upper-case letters, digits, dots, dashes or underscores,
// starting with a letter or digit, e.g. "FLR-001". Input is upper-cased first.
var sku = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{1,39}$`)

// phone: optional; 3 to 30 digits, spaces, "+", "-", "(", ")" or ".".
var phone = regexp.MustCompile(`^[0-9+() .-]{3,30}$`)

// Decimal columns: numeric(precision, scale) means precision-scale digits
// before the point and scale after it.
var (
	toBaseRule       = decimalRule{field: "to_base", intDigits: 12, scale: 6, positive: true} // numeric(18,6), > 0
	sellingPriceRule = decimalRule{field: "selling_price", intDigits: 16, scale: 2}           // numeric(18,2), >= 0
	reorderLevelRule = decimalRule{field: "reorder_level", intDigits: 14, scale: 4}           // numeric(18,4), >= 0
)

// store is what the service needs from the database (*Repository).
type store interface {
	ListSuppliers(ctx context.Context) ([]Supplier, error)
	GetSupplier(ctx context.Context, id int64) (Supplier, error)
	CreateSupplier(ctx context.Context, in SupplierInput) (int64, error)
	UpdateSupplier(ctx context.Context, id int64, in SupplierInput) error
	DeleteSupplier(ctx context.Context, id int64) error

	ListUnits(ctx context.Context) ([]Unit, error)
	GetUnit(ctx context.Context, id int64) (Unit, error)
	CreateUnit(ctx context.Context, in UnitInput) (int64, error)
	UpdateUnit(ctx context.Context, id int64, in UnitInput) error
	DeleteUnit(ctx context.Context, id int64) error

	ListCategories(ctx context.Context) ([]Category, error)
	GetCategory(ctx context.Context, id int64) (Category, error)
	CreateCategory(ctx context.Context, in CategoryInput) (int64, error)
	UpdateCategory(ctx context.Context, id int64, in CategoryInput) error
	DeleteCategory(ctx context.Context, id int64) error

	ListItems(ctx context.Context) ([]Item, error)
	GetItem(ctx context.Context, id int64) (ItemDetail, error)
	CreateItem(ctx context.Context, in ItemInput) (int64, error)
	UpdateItem(ctx context.Context, id int64, in ItemInput) error
	DeleteItem(ctx context.Context, id int64) error
	ItemOptions(ctx context.Context) (ItemOptions, error)

	ListItemSuppliers(ctx context.Context, itemID int64) ([]SupplierLink, error)
	AddItemSupplier(ctx context.Context, itemID int64, in SupplierLinkInput, createdBy int64) error
	UpdateItemSupplier(ctx context.Context, itemID, linkID int64, in SupplierLinkInput) error
	RemoveItemSupplier(ctx context.Context, itemID, linkID int64) error
	ListSupplierItems(ctx context.Context, supplierID int64) ([]SuppliedItem, error)
}

// Service holds the rules for the inventory master data. It knows nothing
// about HTTP; the routes have already checked the caller's permission.
//
// Rules that depend on other rows (an item's unit and category must be
// active, a unit used by items keeps its dimension and to_base, an item in
// use keeps its base unit) are checked by the repository inside the write's
// transaction, so a concurrent change can't slip between check and write.
type Service struct {
	store store
}

func NewService(repo *Repository) *Service {
	return &Service{store: repo}
}

// ---- Suppliers ----

func (s *Service) ListSuppliers(ctx context.Context) ([]Supplier, error) {
	return s.store.ListSuppliers(ctx)
}

func (s *Service) GetSupplier(ctx context.Context, id int64) (Supplier, error) {
	return s.store.GetSupplier(ctx, id)
}

// CreateSupplier adds an active supplier.
func (s *Service) CreateSupplier(ctx context.Context, in SupplierInput) (Supplier, error) {
	in.IsActive = true
	in, err := cleanSupplier(in)
	if err != nil {
		return Supplier{}, err
	}
	id, err := s.store.CreateSupplier(ctx, in)
	if err != nil {
		return Supplier{}, err
	}
	return s.store.GetSupplier(ctx, id)
}

// UpdateSupplier replaces every editable field of the supplier.
func (s *Service) UpdateSupplier(ctx context.Context, id int64, in SupplierInput) (Supplier, error) {
	in, err := cleanSupplier(in)
	if err != nil {
		return Supplier{}, err
	}
	if err := s.store.UpdateSupplier(ctx, id, in); err != nil {
		return Supplier{}, err
	}
	return s.store.GetSupplier(ctx, id)
}

func (s *Service) DeleteSupplier(ctx context.Context, id int64) error {
	return s.store.DeleteSupplier(ctx, id)
}

// ---- Units ----

func (s *Service) ListUnits(ctx context.Context) ([]Unit, error) {
	return s.store.ListUnits(ctx)
}

func (s *Service) GetUnit(ctx context.Context, id int64) (Unit, error) {
	return s.store.GetUnit(ctx, id)
}

// CreateUnit adds an active unit.
func (s *Service) CreateUnit(ctx context.Context, in UnitInput) (Unit, error) {
	in.IsActive = true
	in, err := cleanUnit(in)
	if err != nil {
		return Unit{}, err
	}
	id, err := s.store.CreateUnit(ctx, in)
	if err != nil {
		return Unit{}, err
	}
	return s.store.GetUnit(ctx, id)
}

// UpdateUnit replaces the unit's code, name, dimension, to_base and active
// flag. Once items use the unit, its dimension and to_base can't change
// (their stock is counted in it); the code and name can.
func (s *Service) UpdateUnit(ctx context.Context, id int64, in UnitInput) (Unit, error) {
	in, err := cleanUnit(in)
	if err != nil {
		return Unit{}, err
	}
	if err := s.store.UpdateUnit(ctx, id, in); err != nil {
		return Unit{}, err
	}
	return s.store.GetUnit(ctx, id)
}

// DeleteUnit deletes a unit no item uses.
func (s *Service) DeleteUnit(ctx context.Context, id int64) error {
	return s.store.DeleteUnit(ctx, id)
}

// ---- Item categories ----

func (s *Service) ListCategories(ctx context.Context) ([]Category, error) {
	return s.store.ListCategories(ctx)
}

func (s *Service) GetCategory(ctx context.Context, id int64) (Category, error) {
	return s.store.GetCategory(ctx, id)
}

// CreateCategory adds an active category.
func (s *Service) CreateCategory(ctx context.Context, in CategoryInput) (Category, error) {
	in.IsActive = true
	in, err := cleanCategory(in)
	if err != nil {
		return Category{}, err
	}
	id, err := s.store.CreateCategory(ctx, in)
	if err != nil {
		return Category{}, err
	}
	return s.store.GetCategory(ctx, id)
}

// UpdateCategory replaces the category's name and active flag.
func (s *Service) UpdateCategory(ctx context.Context, id int64, in CategoryInput) (Category, error) {
	in, err := cleanCategory(in)
	if err != nil {
		return Category{}, err
	}
	if err := s.store.UpdateCategory(ctx, id, in); err != nil {
		return Category{}, err
	}
	return s.store.GetCategory(ctx, id)
}

// DeleteCategory deletes a category no item uses.
func (s *Service) DeleteCategory(ctx context.Context, id int64) error {
	return s.store.DeleteCategory(ctx, id)
}

// ---- Items ----

func (s *Service) ListItems(ctx context.Context) ([]Item, error) {
	return s.store.ListItems(ctx)
}

func (s *Service) GetItem(ctx context.Context, id int64) (ItemDetail, error) {
	return s.store.GetItem(ctx, id)
}

// ItemOptions lists the units and categories an item form can offer.
func (s *Service) ItemOptions(ctx context.Context) (ItemOptions, error) {
	return s.store.ItemOptions(ctx)
}

// CreateItem adds an active item. Its unit and category must be active.
func (s *Service) CreateItem(ctx context.Context, in ItemInput) (ItemDetail, error) {
	in.IsActive = true
	in, err := cleanItem(in)
	if err != nil {
		return ItemDetail{}, err
	}
	id, err := s.store.CreateItem(ctx, in)
	if err != nil {
		return ItemDetail{}, err
	}
	return s.store.GetItem(ctx, id)
}

// UpdateItem replaces every editable field of the item. A unit or category
// the item already has may be inactive; a newly chosen one must be active.
// The base unit can't change once the item is in use.
func (s *Service) UpdateItem(ctx context.Context, id int64, in ItemInput) (ItemDetail, error) {
	in, err := cleanItem(in)
	if err != nil {
		return ItemDetail{}, err
	}
	if err := s.store.UpdateItem(ctx, id, in); err != nil {
		return ItemDetail{}, err
	}
	return s.store.GetItem(ctx, id)
}

// DeleteItem deletes an item nothing refers to yet, together with its
// supplier links (they are part of the item's own data).
func (s *Service) DeleteItem(ctx context.Context, id int64) error {
	return s.store.DeleteItem(ctx, id)
}

// ---- Supplier links ----

// ListItemSuppliers lists the suppliers an item can be bought from, main
// supplier first.
func (s *Service) ListItemSuppliers(ctx context.Context, itemID int64) ([]SupplierLink, error) {
	return s.store.ListItemSuppliers(ctx, itemID)
}

// AddItemSupplier links an active supplier to the item and returns the
// item's new supplier list. Making it the main supplier unmarks the
// previous one.
func (s *Service) AddItemSupplier(ctx context.Context, itemID int64, in SupplierLinkInput, createdBy int64) ([]SupplierLink, error) {
	if in.SupplierID <= 0 {
		return nil, invalid("supplier_id must be a positive number")
	}
	in, err := cleanLink(in)
	if err != nil {
		return nil, err
	}
	if err := s.store.AddItemSupplier(ctx, itemID, in, createdBy); err != nil {
		return nil, err
	}
	return s.store.ListItemSuppliers(ctx, itemID)
}

// UpdateItemSupplier changes a link's supplier code, main flag and note. The
// supplier may have become inactive since; the link is kept as it is.
func (s *Service) UpdateItemSupplier(ctx context.Context, itemID, linkID int64, in SupplierLinkInput) ([]SupplierLink, error) {
	in, err := cleanLink(in)
	if err != nil {
		return nil, err
	}
	if err := s.store.UpdateItemSupplier(ctx, itemID, linkID, in); err != nil {
		return nil, err
	}
	return s.store.ListItemSuppliers(ctx, itemID)
}

// RemoveItemSupplier deletes a link of the item.
func (s *Service) RemoveItemSupplier(ctx context.Context, itemID, linkID int64) error {
	return s.store.RemoveItemSupplier(ctx, itemID, linkID)
}

// ListSupplierItems lists the items a supplier is linked to, by name.
func (s *Service) ListSupplierItems(ctx context.Context, supplierID int64) ([]SuppliedItem, error) {
	return s.store.ListSupplierItems(ctx, supplierID)
}

// ---- Input checks ----

func cleanSupplier(in SupplierInput) (SupplierInput, error) {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	if !shortCode.MatchString(in.Code) {
		return in, invalid(shortCodeHint)
	}
	var err error
	if in.Name, err = cleanText("name", in.Name, maxNameLen); err != nil {
		return in, err
	}
	in.Phone = strings.TrimSpace(in.Phone)
	if in.Phone != "" && !phone.MatchString(in.Phone) {
		return in, invalid("phone must be 3 to 30 digits, spaces or + - ( ) .")
	}
	in.Email = strings.TrimSpace(in.Email)
	if in.Email != "" {
		addr, err := mail.ParseAddress(in.Email)
		if err != nil || addr.Name != "" || addr.Address != in.Email || len(in.Email) > maxEmailLen {
			return in, invalid("email must be a valid address like name@example.com")
		}
	}
	in.Address = strings.TrimSpace(in.Address)
	if utf8.RuneCountInString(in.Address) > maxAddressLen {
		return in, invalid("address must be at most %d characters", maxAddressLen)
	}
	if in.ContactName, err = optionalText("contact_name", in.ContactName, maxNameLen); err != nil {
		return in, err
	}
	in.ContactPhone = strings.TrimSpace(in.ContactPhone)
	if in.ContactPhone != "" && !phone.MatchString(in.ContactPhone) {
		return in, invalid("contact_phone must be 3 to 30 digits, spaces or + - ( ) .")
	}
	if in.Notes, err = optionalText("notes", in.Notes, maxNotesLen); err != nil {
		return in, err
	}
	return in, nil
}

func cleanLink(in SupplierLinkInput) (SupplierLinkInput, error) {
	var err error
	if in.SupplierSKU, err = optionalText("supplier_sku", in.SupplierSKU, maxSupplierSKULen); err != nil {
		return in, err
	}
	if in.Note, err = optionalText("note", in.Note, maxLinkNoteLen); err != nil {
		return in, err
	}
	return in, nil
}

func cleanUnit(in UnitInput) (UnitInput, error) {
	in.Code = strings.ToLower(strings.TrimSpace(in.Code))
	if !unitCode.MatchString(in.Code) {
		return in, invalid("code must be 1 to 20 lowercase letters, digits or underscores, starting with a letter, e.g. kg")
	}
	var err error
	if in.Name, err = cleanText("name", in.Name, maxNameLen); err != nil {
		return in, err
	}
	in.Dimension = strings.TrimSpace(in.Dimension)
	if !slices.Contains(Dimensions, in.Dimension) {
		return in, invalid("dimension must be one of %s", strings.Join(Dimensions, ", "))
	}
	if in.ToBase, err = toBaseRule.clean(in.ToBase); err != nil {
		return in, err
	}
	return in, nil
}

func cleanCategory(in CategoryInput) (CategoryInput, error) {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	if !shortCode.MatchString(in.Code) {
		return in, invalid(shortCodeHint)
	}
	var err error
	in.Name, err = cleanText("name", in.Name, maxNameLen)
	return in, err
}

func cleanItem(in ItemInput) (ItemInput, error) {
	in.SKU = strings.ToUpper(strings.TrimSpace(in.SKU))
	if !sku.MatchString(in.SKU) {
		return in, invalid("sku must be 2 to 40 letters, digits, dots, dashes or underscores, starting with a letter or digit")
	}
	var err error
	if in.Name, err = cleanText("name", in.Name, maxNameLen); err != nil {
		return in, err
	}
	in.ItemType = strings.TrimSpace(in.ItemType)
	if !slices.Contains(ItemTypes, in.ItemType) {
		return in, invalid("item_type must be one of %s", strings.Join(ItemTypes, ", "))
	}
	if in.CategoryID != nil && *in.CategoryID <= 0 {
		return in, invalid("category_id must be a positive number, or null for no category")
	}
	if in.BaseUnitID <= 0 {
		return in, invalid("base_unit_id must be a positive number")
	}
	if in.SellingPrice != nil {
		price, err := sellingPriceRule.clean(*in.SellingPrice)
		if err != nil {
			return in, err
		}
		in.SellingPrice = &price
	}
	if in.IsSellable && in.SellingPrice == nil {
		return in, invalid("selling_price is required for a sellable item")
	}
	in.TaxRateCode = strings.TrimSpace(in.TaxRateCode)
	if utf8.RuneCountInString(in.TaxRateCode) > maxTaxCodeLen {
		return in, invalid("tax_rate_code must be at most %d characters", maxTaxCodeLen)
	}
	if d := in.ShelfLifeDays; d != nil && (*d < minShelfLifeDays || *d > maxShelfLifeDays) {
		return in, invalid("shelf_life_days must be %d to %d", minShelfLifeDays, maxShelfLifeDays)
	}
	if in.ReorderLevel != nil {
		level, err := reorderLevelRule.clean(*in.ReorderLevel)
		if err != nil {
			return in, err
		}
		in.ReorderLevel = &level
	}
	return in, nil
}

// cleanText trims a required text field and checks its length.
func cleanText(field, value string, maxLen int) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", invalid("%s is required", field)
	}
	if utf8.RuneCountInString(value) > maxLen {
		return "", invalid("%s must be at most %d characters", field, maxLen)
	}
	return value, nil
}

// optionalText trims an optional text field and checks its length.
func optionalText(field, value string, maxLen int) (string, error) {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > maxLen {
		return "", invalid("%s must be at most %d characters", field, maxLen)
	}
	return value, nil
}

// plainDecimal: digits with an optional fraction, e.g. "12" or "0.25". No
// sign, no exponent.
var plainDecimal = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

// decimalRule checks a value for a numeric(precision, scale) column, so
// PostgreSQL neither rounds it nor rejects it with a 500.
type decimalRule struct {
	field     string
	intDigits int  // precision - scale
	scale     int  // digits after the point
	positive  bool // > 0; otherwise >= 0
}

// clean returns the value without leading zeros, e.g. "007.50" -> "7.50".
func (r decimalRule) clean(value string) (string, error) {
	value = strings.TrimSpace(value)
	if !plainDecimal.MatchString(value) {
		if r.positive {
			return "", invalid("%s must be a number greater than 0, e.g. 1000 or 0.5", r.field)
		}
		return "", invalid("%s must be a number of at least 0, e.g. 15000 or 2.5", r.field)
	}
	whole, frac, _ := strings.Cut(value, ".")
	whole = strings.TrimLeft(whole, "0")
	if len(whole) > r.intDigits {
		return "", invalid("%s must have at most %d digits before the decimal point", r.field, r.intDigits)
	}
	if len(frac) > r.scale {
		return "", invalid("%s must have at most %d decimal places", r.field, r.scale)
	}
	if r.positive && strings.Trim(whole+frac, "0") == "" {
		return "", invalid("%s must be greater than 0", r.field)
	}
	if whole == "" {
		whole = "0"
	}
	if frac == "" {
		return whole, nil
	}
	return whole + "." + frac, nil
}
