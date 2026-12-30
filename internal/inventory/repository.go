package inventory

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository holds the SQL for inventory.suppliers, units, item_categories
// and items. Decimal columns are read as text (::text) and written from
// checked strings, so values never pass through float64.
type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// ---- Suppliers ----

// Empty optional fields are stored as NULL and read back as "".
const selectSuppliers = `
	SELECT id, code, name, COALESCE(phone, ''), COALESCE(email, ''), COALESCE(address, ''),
	       COALESCE(contact_name, ''), COALESCE(contact_phone, ''), COALESCE(notes, ''), is_active
	FROM inventory.suppliers`

func supplierFields(s *Supplier) []any {
	return []any{&s.ID, &s.Code, &s.Name, &s.Phone, &s.Email, &s.Address, &s.ContactName, &s.ContactPhone, &s.Notes, &s.IsActive}
}

// ListSuppliers returns every supplier, active and inactive, by name.
func (r *Repository) ListSuppliers(ctx context.Context) ([]Supplier, error) {
	return queryList(ctx, r.db, "suppliers", selectSuppliers+` ORDER BY name, code`, supplierFields)
}

func (r *Repository) GetSupplier(ctx context.Context, id int64) (Supplier, error) {
	var s Supplier
	err := r.db.QueryRow(ctx, selectSuppliers+` WHERE id = $1`, id).Scan(supplierFields(&s)...)
	return s, getErr(err, "supplier")
}

func (r *Repository) CreateSupplier(ctx context.Context, in SupplierInput) (int64, error) {
	var id int64
	err := r.db.QueryRow(ctx, `
		INSERT INTO inventory.suppliers
		  (code, name, phone, email, address, contact_name, contact_phone, notes, is_active)
		VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), NULLIF($5, ''),
		        NULLIF($6, ''), NULLIF($7, ''), NULLIF($8, ''), $9) RETURNING id`,
		in.Code, in.Name, in.Phone, in.Email, in.Address, in.ContactName, in.ContactPhone, in.Notes, in.IsActive,
	).Scan(&id)
	if isUniqueViolation(err) {
		return 0, conflict("a supplier with code %q already exists", in.Code)
	}
	if err != nil {
		return 0, fmt.Errorf("create supplier: %w", err)
	}
	return id, nil
}

func (r *Repository) UpdateSupplier(ctx context.Context, id int64, in SupplierInput) error {
	tag, err := r.db.Exec(ctx, `
		UPDATE inventory.suppliers
		SET code = $2, name = $3, phone = NULLIF($4, ''), email = NULLIF($5, ''), address = NULLIF($6, ''),
		    contact_name = NULLIF($7, ''), contact_phone = NULLIF($8, ''), notes = NULLIF($9, ''),
		    is_active = $10
		WHERE id = $1`,
		id, in.Code, in.Name, in.Phone, in.Email, in.Address, in.ContactName, in.ContactPhone, in.Notes, in.IsActive)
	if isUniqueViolation(err) {
		return conflict("a supplier with code %q already exists", in.Code)
	}
	return writeErr(err, tag, "update", "supplier")
}

// DeleteSupplier fails with a conflict while the supplier is linked to items
// (and, later, has purchase orders).
func (r *Repository) DeleteSupplier(ctx context.Context, id int64) error {
	tag, err := r.db.Exec(ctx, `DELETE FROM inventory.suppliers WHERE id = $1`, id)
	if isForeignKeyViolation(err) {
		return conflict("the supplier is linked to items; remove it from those items or make it inactive instead")
	}
	return writeErr(err, tag, "delete", "supplier")
}

// ---- Units ----

const selectUnits = `
	SELECT u.id, u.code, u.name, u.dimension, u.to_base::text, u.is_active,
	       (SELECT count(*) FROM inventory.items i WHERE i.base_unit_id = u.id)
	FROM inventory.units u`

func unitFields(u *Unit) []any {
	return []any{&u.ID, &u.Code, &u.Name, &u.Dimension, &u.ToBase, &u.IsActive, &u.ItemCount}
}

// ListUnits returns every unit, active and inactive, by name.
func (r *Repository) ListUnits(ctx context.Context) ([]Unit, error) {
	return queryList(ctx, r.db, "units", selectUnits+` ORDER BY u.name, u.code`, unitFields)
}

func (r *Repository) GetUnit(ctx context.Context, id int64) (Unit, error) {
	var u Unit
	err := r.db.QueryRow(ctx, selectUnits+` WHERE u.id = $1`, id).Scan(unitFields(&u)...)
	return u, getErr(err, "unit")
}

func (r *Repository) CreateUnit(ctx context.Context, in UnitInput) (int64, error) {
	var id int64
	err := r.db.QueryRow(ctx, `
		INSERT INTO inventory.units (code, name, dimension, to_base, is_active)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		in.Code, in.Name, in.Dimension, in.ToBase, in.IsActive,
	).Scan(&id)
	if isUniqueViolation(err) {
		return 0, conflict("a unit with code %q already exists", in.Code)
	}
	if err != nil {
		return 0, fmt.Errorf("create unit: %w", err)
	}
	return id, nil
}

// UpdateUnit refuses to change the dimension or to_base of a unit that
// items use: their stock and recipes are counted in it. FOR UPDATE also
// makes a concurrent item insert (which locks the unit FOR KEY SHARE) wait.
func (r *Repository) UpdateUnit(ctx context.Context, id int64, in UnitInput) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var dimension string
		var sameToBase bool
		err := tx.QueryRow(ctx, `
			SELECT dimension, to_base = $2::numeric FROM inventory.units WHERE id = $1 FOR UPDATE`,
			id, in.ToBase).Scan(&dimension, &sameToBase)
		if err := getErr(err, "unit"); err != nil {
			return err
		}
		if dimension != in.Dimension || !sameToBase {
			var used bool
			if err := tx.QueryRow(ctx,
				`SELECT EXISTS (SELECT 1 FROM inventory.items WHERE base_unit_id = $1)`, id,
			).Scan(&used); err != nil {
				return fmt.Errorf("check unit use: %w", err)
			}
			if used {
				return conflict("items use this unit, so its dimension and to_base can't change; add a new unit instead")
			}
		}
		_, err = tx.Exec(ctx, `
			UPDATE inventory.units
			SET code = $2, name = $3, dimension = $4, to_base = $5, is_active = $6
			WHERE id = $1`, id, in.Code, in.Name, in.Dimension, in.ToBase, in.IsActive)
		if isUniqueViolation(err) {
			return conflict("a unit with code %q already exists", in.Code)
		}
		if err != nil {
			return fmt.Errorf("update unit: %w", err)
		}
		return nil
	})
}

func (r *Repository) DeleteUnit(ctx context.Context, id int64) error {
	tag, err := r.db.Exec(ctx, `DELETE FROM inventory.units WHERE id = $1`, id)
	if isForeignKeyViolation(err) {
		return conflict("the unit is used by items; make it inactive instead")
	}
	return writeErr(err, tag, "delete", "unit")
}

// ---- Item categories ----

const selectCategories = `
	SELECT c.id, c.code, c.name, c.is_active,
	       (SELECT count(*) FROM inventory.items i WHERE i.category_id = c.id)
	FROM inventory.item_categories c`

func categoryFields(c *Category) []any {
	return []any{&c.ID, &c.Code, &c.Name, &c.IsActive, &c.ItemCount}
}

// categoryConflict names the taken value: both code and name are unique.
func categoryConflict(err error, in CategoryInput) error {
	if constraintName(err) == "item_categories_code_key" {
		return conflict("a category with code %q already exists", in.Code)
	}
	return conflict("a category named %q already exists", in.Name)
}

// ListCategories returns every category, active and inactive, by name.
func (r *Repository) ListCategories(ctx context.Context) ([]Category, error) {
	return queryList(ctx, r.db, "item categories", selectCategories+` ORDER BY c.name`, categoryFields)
}

func (r *Repository) GetCategory(ctx context.Context, id int64) (Category, error) {
	var c Category
	err := r.db.QueryRow(ctx, selectCategories+` WHERE c.id = $1`, id).Scan(categoryFields(&c)...)
	return c, getErr(err, "item category")
}

func (r *Repository) CreateCategory(ctx context.Context, in CategoryInput) (int64, error) {
	var id int64
	err := r.db.QueryRow(ctx, `
		INSERT INTO inventory.item_categories (code, name, is_active) VALUES ($1, $2, $3) RETURNING id`,
		in.Code, in.Name, in.IsActive,
	).Scan(&id)
	if isUniqueViolation(err) {
		return 0, categoryConflict(err, in)
	}
	if err != nil {
		return 0, fmt.Errorf("create item category: %w", err)
	}
	return id, nil
}

func (r *Repository) UpdateCategory(ctx context.Context, id int64, in CategoryInput) error {
	tag, err := r.db.Exec(ctx, `
		UPDATE inventory.item_categories SET code = $2, name = $3, is_active = $4 WHERE id = $1`,
		id, in.Code, in.Name, in.IsActive)
	if isUniqueViolation(err) {
		return categoryConflict(err, in)
	}
	return writeErr(err, tag, "update", "item category")
}

func (r *Repository) DeleteCategory(ctx context.Context, id int64) error {
	tag, err := r.db.Exec(ctx, `DELETE FROM inventory.item_categories WHERE id = $1`, id)
	if isForeignKeyViolation(err) {
		return conflict("the category is used by items; make it inactive instead")
	}
	return writeErr(err, tag, "delete", "item category")
}

// ---- Items ----

const itemColumns = `
	i.id, i.sku, i.name, i.item_type, i.category_id, COALESCE(c.name, ''),
	i.base_unit_id, u.code, u.name, i.is_sellable, i.selling_price::text,
	COALESCE(i.tax_rate_code, ''), i.shelf_life_days, i.reorder_level::text,
	i.is_active, i.created_at, i.updated_at`

const itemFrom = `
	FROM inventory.items i
	JOIN inventory.units u ON u.id = i.base_unit_id
	LEFT JOIN inventory.item_categories c ON c.id = i.category_id`

// itemInUse is true while any row refers to item $1. Quantities in those
// rows are in the item's base unit.
const itemInUse = `(
	EXISTS (SELECT 1 FROM inventory.stock_movements WHERE item_id = $1)
	OR EXISTS (SELECT 1 FROM inventory.recipes WHERE output_item_id = $1)
	OR EXISTS (SELECT 1 FROM inventory.recipe_lines WHERE input_item_id = $1)
	OR EXISTS (SELECT 1 FROM sales.sale_lines WHERE item_id = $1))`

func itemFields(it *Item) []any {
	return []any{
		&it.ID, &it.SKU, &it.Name, &it.ItemType, &it.CategoryID, &it.CategoryName,
		&it.BaseUnitID, &it.BaseUnitCode, &it.BaseUnitName, &it.IsSellable, &it.SellingPrice,
		&it.TaxRateCode, &it.ShelfLifeDays, &it.ReorderLevel,
		&it.IsActive, &it.CreatedAt, &it.UpdatedAt,
	}
}

// ListItems returns every item, active and inactive, by name.
func (r *Repository) ListItems(ctx context.Context) ([]Item, error) {
	return queryList(ctx, r.db, "items", `SELECT `+itemColumns+itemFrom+` ORDER BY i.name, i.sku`, itemFields)
}

func (r *Repository) GetItem(ctx context.Context, id int64) (ItemDetail, error) {
	var d ItemDetail
	err := r.db.QueryRow(ctx, `SELECT `+itemColumns+`, `+itemInUse+itemFrom+` WHERE i.id = $1`, id).
		Scan(append(itemFields(&d.Item), &d.InUse)...)
	return d, getErr(err, "item")
}

// CreateItem checks, in the insert's transaction, that the unit and the
// category exist and are active and that the tax rate code exists. FOR KEY
// SHARE makes a concurrent delete or unit change wait until this commits.
func (r *Repository) CreateItem(ctx context.Context, in ItemInput) (int64, error) {
	var id int64
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if err := lockActive(ctx, tx, `SELECT is_active FROM inventory.units WHERE id = $1 FOR KEY SHARE`, in.BaseUnitID, "unit"); err != nil {
			return err
		}
		if in.CategoryID != nil {
			if err := lockActive(ctx, tx, `SELECT is_active FROM inventory.item_categories WHERE id = $1 FOR KEY SHARE`, *in.CategoryID, "category"); err != nil {
				return err
			}
		}
		if err := checkTaxRate(ctx, tx, in.TaxRateCode); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			INSERT INTO inventory.items
			  (sku, name, item_type, category_id, base_unit_id, is_sellable, selling_price,
			   tax_rate_code, shelf_life_days, reorder_level, is_active)
			VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, ''), $9, $10, $11) RETURNING id`,
			in.SKU, in.Name, in.ItemType, in.CategoryID, in.BaseUnitID, in.IsSellable, in.SellingPrice,
			in.TaxRateCode, in.ShelfLifeDays, in.ReorderLevel, in.IsActive,
		).Scan(&id)
		if isUniqueViolation(err) {
			return conflict("an item with SKU %q already exists", in.SKU)
		}
		if err != nil {
			return fmt.Errorf("create item: %w", err)
		}
		return nil
	})
	return id, err
}

// UpdateItem locks the item FOR UPDATE, so stock movements, recipes and
// sale lines for it (whose foreign keys lock it FOR KEY SHARE) wait. Only a
// changed unit, category or tax rate code is checked: an item may keep a
// unit or category that was made inactive later.
func (r *Repository) UpdateItem(ctx context.Context, id int64, in ItemInput) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var unitID int64
		var categoryID *int64
		var taxCode string
		err := tx.QueryRow(ctx, `
			SELECT base_unit_id, category_id, COALESCE(tax_rate_code, '')
			FROM inventory.items WHERE id = $1 FOR UPDATE`, id).Scan(&unitID, &categoryID, &taxCode)
		if err := getErr(err, "item"); err != nil {
			return err
		}

		if in.BaseUnitID != unitID {
			var inUse bool
			if err := tx.QueryRow(ctx, `SELECT `+itemInUse, id).Scan(&inUse); err != nil {
				return fmt.Errorf("check item use: %w", err)
			}
			if inUse {
				return conflict("the item already has stock movements, recipes or sales, so its base unit can't change")
			}
			if err := lockActive(ctx, tx, `SELECT is_active FROM inventory.units WHERE id = $1 FOR KEY SHARE`, in.BaseUnitID, "unit"); err != nil {
				return err
			}
		}
		if in.CategoryID != nil && (categoryID == nil || *categoryID != *in.CategoryID) {
			if err := lockActive(ctx, tx, `SELECT is_active FROM inventory.item_categories WHERE id = $1 FOR KEY SHARE`, *in.CategoryID, "category"); err != nil {
				return err
			}
		}
		if in.TaxRateCode != taxCode {
			if err := checkTaxRate(ctx, tx, in.TaxRateCode); err != nil {
				return err
			}
		}

		_, err = tx.Exec(ctx, `
			UPDATE inventory.items
			SET sku = $2, name = $3, item_type = $4, category_id = $5, base_unit_id = $6,
			    is_sellable = $7, selling_price = $8, tax_rate_code = NULLIF($9, ''),
			    shelf_life_days = $10, reorder_level = $11, is_active = $12, updated_at = now()
			WHERE id = $1`,
			id, in.SKU, in.Name, in.ItemType, in.CategoryID, in.BaseUnitID,
			in.IsSellable, in.SellingPrice, in.TaxRateCode,
			in.ShelfLifeDays, in.ReorderLevel, in.IsActive)
		if isUniqueViolation(err) {
			return conflict("an item with SKU %q already exists", in.SKU)
		}
		if err != nil {
			return fmt.Errorf("update item: %w", err)
		}
		return nil
	})
}

// DeleteItem deletes the item's supplier links, then the item, in one
// transaction. It fails with a conflict (and keeps the links) while any
// recipe, stock movement or sale line refers to the item.
func (r *Repository) DeleteItem(ctx context.Context, id int64) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM inventory.supplier_items WHERE item_id = $1`, id); err != nil {
			return fmt.Errorf("delete item suppliers: %w", err)
		}
		tag, err := tx.Exec(ctx, `DELETE FROM inventory.items WHERE id = $1`, id)
		if isForeignKeyViolation(err) {
			return conflict("the item is used by recipes, stock movements or sales; make it inactive instead")
		}
		return writeErr(err, tag, "delete", "item")
	})
}

// ItemOptions lists every unit and category, active and inactive, by name.
func (r *Repository) ItemOptions(ctx context.Context) (ItemOptions, error) {
	units, err := queryList(ctx, r.db, "unit options", `
		SELECT id, code, name, dimension, is_active FROM inventory.units ORDER BY name, code`,
		func(u *UnitOption) []any { return []any{&u.ID, &u.Code, &u.Name, &u.Dimension, &u.IsActive} })
	if err != nil {
		return ItemOptions{}, err
	}
	categories, err := queryList(ctx, r.db, "category options", `
		SELECT id, code, name, is_active FROM inventory.item_categories ORDER BY name`,
		func(c *CategoryOption) []any { return []any{&c.ID, &c.Code, &c.Name, &c.IsActive} })
	if err != nil {
		return ItemOptions{}, err
	}
	suppliers, err := queryList(ctx, r.db, "supplier options", `
		SELECT id, code, name, is_active FROM inventory.suppliers ORDER BY name, code`,
		func(s *SupplierOption) []any { return []any{&s.ID, &s.Code, &s.Name, &s.IsActive} })
	if err != nil {
		return ItemOptions{}, err
	}
	return ItemOptions{Units: units, Categories: categories, Suppliers: suppliers}, nil
}

// ---- Supplier links ----

// ListItemSuppliers: main supplier first, then by name. 404 for a missing item.
func (r *Repository) ListItemSuppliers(ctx context.Context, itemID int64) ([]SupplierLink, error) {
	if err := r.mustExist(ctx, `SELECT EXISTS (SELECT 1 FROM inventory.items WHERE id = $1)`, itemID, "item"); err != nil {
		return nil, err
	}
	return queryList(ctx, r.db, "item suppliers", `
		SELECT l.id, l.supplier_id, s.code, s.name, s.is_active, COALESCE(l.supplier_sku, ''),
		       l.is_preferred, COALESCE(l.note, ''), l.created_at
		FROM inventory.supplier_items l
		JOIN inventory.suppliers s ON s.id = l.supplier_id
		WHERE l.item_id = $1
		ORDER BY l.is_preferred DESC, s.name, l.id`,
		func(l *SupplierLink) []any {
			return []any{&l.ID, &l.SupplierID, &l.SupplierCode, &l.SupplierName, &l.SupplierActive, &l.SupplierSKU,
				&l.IsPreferred, &l.Note, &l.CreatedAt}
		}, itemID)
}

// ListSupplierItems: by item name. 404 for a missing supplier.
func (r *Repository) ListSupplierItems(ctx context.Context, supplierID int64) ([]SuppliedItem, error) {
	if err := r.mustExist(ctx, `SELECT EXISTS (SELECT 1 FROM inventory.suppliers WHERE id = $1)`, supplierID, "supplier"); err != nil {
		return nil, err
	}
	return queryList(ctx, r.db, "supplier items", `
		SELECT l.id, i.id, i.sku, i.name, i.is_active, COALESCE(l.supplier_sku, ''), l.is_preferred
		FROM inventory.supplier_items l
		JOIN inventory.items i ON i.id = l.item_id
		WHERE l.supplier_id = $1
		ORDER BY i.name, i.sku`,
		func(s *SuppliedItem) []any {
			return []any{&s.LinkID, &s.ItemID, &s.SKU, &s.Name, &s.ItemActive, &s.SupplierSKU, &s.IsPreferred}
		}, supplierID)
}

// AddItemSupplier locks the item FOR UPDATE, so changes to one item's
// supplier list run one after the other (only one can become the main
// supplier). The supplier must exist and be active; FOR KEY SHARE makes a
// concurrent delete of it wait.
func (r *Repository) AddItemSupplier(ctx context.Context, itemID int64, in SupplierLinkInput, createdBy int64) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if err := lockItem(ctx, tx, itemID); err != nil {
			return err
		}
		if err := lockActive(ctx, tx, `SELECT is_active FROM inventory.suppliers WHERE id = $1 FOR KEY SHARE`, in.SupplierID, "supplier"); err != nil {
			return err
		}
		if in.IsPreferred {
			if err := unsetPreferred(ctx, tx, itemID, 0); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO inventory.supplier_items (supplier_id, item_id, supplier_sku, is_preferred, note, created_by)
			VALUES ($1, $2, NULLIF($3, ''), $4, NULLIF($5, ''), $6)`,
			in.SupplierID, itemID, in.SupplierSKU, in.IsPreferred, in.Note, createdBy)
		if isUniqueViolation(err) {
			return conflict("the supplier is already linked to this item")
		}
		if err != nil {
			return fmt.Errorf("add item supplier: %w", err)
		}
		return nil
	})
}

// UpdateItemSupplier changes one link of the item; 404 if the link belongs
// to another item.
func (r *Repository) UpdateItemSupplier(ctx context.Context, itemID, linkID int64, in SupplierLinkInput) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if err := lockItem(ctx, tx, itemID); err != nil {
			return err
		}
		if in.IsPreferred {
			if err := unsetPreferred(ctx, tx, itemID, linkID); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `
			UPDATE inventory.supplier_items
			SET supplier_sku = NULLIF($3, ''), is_preferred = $4, note = NULLIF($5, '')
			WHERE id = $2 AND item_id = $1`,
			itemID, linkID, in.SupplierSKU, in.IsPreferred, in.Note)
		return writeErr(err, tag, "update", "supplier link")
	})
}

func (r *Repository) RemoveItemSupplier(ctx context.Context, itemID, linkID int64) error {
	tag, err := r.db.Exec(ctx,
		`DELETE FROM inventory.supplier_items WHERE id = $2 AND item_id = $1`, itemID, linkID)
	return writeErr(err, tag, "delete", "supplier link")
}

// lockItem locks an item row FOR UPDATE; a missing item is a not-found error.
func lockItem(ctx context.Context, tx pgx.Tx, itemID int64) error {
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM inventory.items WHERE id = $1 FOR UPDATE`, itemID).Scan(&id)
	return getErr(err, "item")
}

// unsetPreferred unmarks the item's main supplier, except link keepID.
func unsetPreferred(ctx context.Context, tx pgx.Tx, itemID, keepID int64) error {
	if _, err := tx.Exec(ctx, `
		UPDATE inventory.supplier_items SET is_preferred = false
		WHERE item_id = $1 AND is_preferred AND id <> $2`, itemID, keepID); err != nil {
		return fmt.Errorf("unset main supplier: %w", err)
	}
	return nil
}

// mustExist runs a "SELECT EXISTS (...)" query; false is a not-found error.
func (r *Repository) mustExist(ctx context.Context, query string, id int64, what string) error {
	var ok bool
	if err := r.db.QueryRow(ctx, query, id).Scan(&ok); err != nil {
		return fmt.Errorf("find %s: %w", what, err)
	}
	if !ok {
		return notFound(what)
	}
	return nil
}

// ---- Helpers ----

// queryList runs a query and scans each row into a new T. Never nil, so an
// empty list is [] in JSON.
func queryList[T any](ctx context.Context, db *pgxpool.Pool, what, query string, fields func(*T) []any, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", what, err)
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (T, error) {
		var v T
		err := row.Scan(fields(&v)...)
		return v, err
	})
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", what, err)
	}
	if list == nil {
		list = []T{}
	}
	return list, nil
}

// lockActive runs a "SELECT is_active ... FOR KEY SHARE" for an id from the
// request body. A missing or inactive row is an invalid-request error.
func lockActive(ctx context.Context, tx pgx.Tx, query string, id int64, what string) error {
	var active bool
	err := tx.QueryRow(ctx, query, id).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid("unknown %s %d", what, id)
	}
	if err != nil {
		return fmt.Errorf("find %s: %w", what, err)
	}
	if !active {
		return invalid("the %s is inactive; choose an active one", what)
	}
	return nil
}

// checkTaxRate: a non-empty code must match a sales.tax_rates row (any
// period; the rate itself is picked at sale time).
func checkTaxRate(ctx context.Context, tx pgx.Tx, code string) error {
	if code == "" {
		return nil
	}
	var exists bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM sales.tax_rates WHERE code = $1)`, code,
	).Scan(&exists); err != nil {
		return fmt.Errorf("check tax rate: %w", err)
	}
	if !exists {
		return invalid("unknown tax_rate_code %q", code)
	}
	return nil
}

// getErr turns "no rows" into a not-found error.
func getErr(err error, what string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(what)
	}
	if err != nil {
		return fmt.Errorf("get %s: %w", what, err)
	}
	return nil
}

// writeErr wraps an UPDATE or DELETE result: an error, or no row matched.
func writeErr(err error, tag pgconn.CommandTag, op, what string) error {
	if err != nil {
		return fmt.Errorf("%s %s: %w", op, what, err)
	}
	if tag.RowsAffected() == 0 {
		return notFound(what)
	}
	return nil
}

// constraintName is the constraint a PostgreSQL error is about, or "".
func constraintName(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.ConstraintName
	}
	return ""
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}
