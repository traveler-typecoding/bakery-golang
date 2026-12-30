package inventory

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"bakery-golang/internal/auth"
	"bakery-golang/internal/requestid"
)

// fakeStore records the last write. Row 1 of each table exists and is in
// use (delete gives 409); row 2 exists and is free; anything else is
// missing. Taken: supplier none, unit code "kg", category "Bread", SKU "FLR-001".
type fakeStore struct {
	gotSupplier  SupplierInput
	gotUnit      UnitInput
	gotCategory  CategoryInput
	gotItem      ItemInput
	gotLink      SupplierLinkInput
	gotCreatedBy int64
	writes       int
}

func exists(id int64) bool { return id == 1 || id == 2 }

func inUse(id int64, what string) error {
	switch id {
	case 1:
		return conflict("the %s is in use; make it inactive instead", what)
	case 2:
		return nil
	}
	return notFound(what)
}

func (f *fakeStore) ListSuppliers(context.Context) ([]Supplier, error) {
	return []Supplier{{ID: 1, Name: "PT Tepung", IsActive: true}}, nil
}

func (f *fakeStore) GetSupplier(_ context.Context, id int64) (Supplier, error) {
	if !exists(id) {
		return Supplier{}, notFound("supplier")
	}
	in := f.gotSupplier
	return Supplier{ID: id, Code: in.Code, Name: in.Name, Phone: in.Phone, Email: in.Email, Address: in.Address,
		ContactName: in.ContactName, ContactPhone: in.ContactPhone, Notes: in.Notes, IsActive: in.IsActive}, nil
}

func (f *fakeStore) CreateSupplier(_ context.Context, in SupplierInput) (int64, error) {
	f.writes++
	f.gotSupplier = in
	if in.Code == "TPG" {
		return 0, conflict("a supplier with code %q already exists", in.Code)
	}
	return 2, nil
}

func (f *fakeStore) UpdateSupplier(_ context.Context, id int64, in SupplierInput) error {
	f.writes++
	f.gotSupplier = in
	if !exists(id) {
		return notFound("supplier")
	}
	return nil
}

func (f *fakeStore) DeleteSupplier(_ context.Context, id int64) error {
	f.writes++
	return inUse(id, "supplier")
}

func (f *fakeStore) ListUnits(context.Context) ([]Unit, error) {
	return []Unit{{ID: 1, Code: "kg", Name: "Kilogram", Dimension: "mass", ToBase: "1000.000000", IsActive: true, ItemCount: 3}}, nil
}

func (f *fakeStore) GetUnit(_ context.Context, id int64) (Unit, error) {
	if !exists(id) {
		return Unit{}, notFound("unit")
	}
	in := f.gotUnit
	return Unit{ID: id, Code: in.Code, Name: in.Name, Dimension: in.Dimension, ToBase: in.ToBase + ".000000", IsActive: in.IsActive}, nil
}

func (f *fakeStore) CreateUnit(_ context.Context, in UnitInput) (int64, error) {
	f.writes++
	f.gotUnit = in
	if in.Code == "kg" {
		return 0, conflict("a unit with code %q already exists", in.Code)
	}
	return 2, nil
}

func (f *fakeStore) UpdateUnit(_ context.Context, id int64, in UnitInput) error {
	f.writes++
	f.gotUnit = in
	if !exists(id) {
		return notFound("unit")
	}
	if id == 1 && in.ToBase != "1000" {
		return conflict("items use this unit, so its dimension and to_base can't change; add a new unit instead")
	}
	return nil
}

func (f *fakeStore) DeleteUnit(_ context.Context, id int64) error {
	f.writes++
	return inUse(id, "unit")
}

func (f *fakeStore) ListCategories(context.Context) ([]Category, error) {
	return []Category{{ID: 1, Name: "Bread", IsActive: true, ItemCount: 2}}, nil
}

func (f *fakeStore) GetCategory(_ context.Context, id int64) (Category, error) {
	if !exists(id) {
		return Category{}, notFound("item category")
	}
	return Category{ID: id, Code: f.gotCategory.Code, Name: f.gotCategory.Name, IsActive: f.gotCategory.IsActive}, nil
}

func (f *fakeStore) CreateCategory(_ context.Context, in CategoryInput) (int64, error) {
	f.writes++
	f.gotCategory = in
	if in.Name == "Bread" {
		return 0, conflict("a category named %q already exists", in.Name)
	}
	if in.Code == "BRD" {
		return 0, conflict("a category with code %q already exists", in.Code)
	}
	return 2, nil
}

func (f *fakeStore) UpdateCategory(_ context.Context, id int64, in CategoryInput) error {
	f.writes++
	f.gotCategory = in
	if !exists(id) {
		return notFound("item category")
	}
	return nil
}

func (f *fakeStore) DeleteCategory(_ context.Context, id int64) error {
	f.writes++
	return inUse(id, "category")
}

func (f *fakeStore) ListItems(context.Context) ([]Item, error) {
	price := "15000.00"
	return []Item{{ID: 1, SKU: "BRD-001", Name: "White Bread", ItemType: "finished_good", BaseUnitID: 3, IsSellable: true, SellingPrice: &price, IsActive: true}}, nil
}

func (f *fakeStore) GetItem(_ context.Context, id int64) (ItemDetail, error) {
	if !exists(id) {
		return ItemDetail{}, notFound("item")
	}
	in := f.gotItem
	return ItemDetail{Item: Item{
		ID: id, SKU: in.SKU, Name: in.Name, ItemType: in.ItemType, CategoryID: in.CategoryID,
		BaseUnitID: in.BaseUnitID, IsSellable: in.IsSellable, SellingPrice: in.SellingPrice,
		ShelfLifeDays: in.ShelfLifeDays, ReorderLevel: in.ReorderLevel, IsActive: in.IsActive,
	}, InUse: id == 1}, nil
}

func (f *fakeStore) CreateItem(_ context.Context, in ItemInput) (int64, error) {
	f.writes++
	f.gotItem = in
	if in.SKU == "FLR-001" {
		return 0, conflict("an item with SKU %q already exists", in.SKU)
	}
	return 2, nil
}

func (f *fakeStore) UpdateItem(_ context.Context, id int64, in ItemInput) error {
	f.writes++
	f.gotItem = in
	if !exists(id) {
		return notFound("item")
	}
	return nil
}

func (f *fakeStore) DeleteItem(_ context.Context, id int64) error {
	f.writes++
	return inUse(id, "item")
}

func (f *fakeStore) ItemOptions(context.Context) (ItemOptions, error) {
	return ItemOptions{
		Units:      []UnitOption{{ID: 1, Code: "kg", Name: "Kilogram", Dimension: "mass", IsActive: true}},
		Categories: []CategoryOption{{ID: 1, Code: "BRD", Name: "Bread", IsActive: false}},
		Suppliers:  []SupplierOption{{ID: 1, Name: "PT Tepung", IsActive: true}},
	}, nil
}

// Supplier links: item 1 and 2 exist; link 7 belongs to item 1. Supplier 1
// is active and already linked to item 1, supplier 3 is inactive.
func (f *fakeStore) ListItemSuppliers(_ context.Context, itemID int64) ([]SupplierLink, error) {
	if !exists(itemID) {
		return nil, notFound("item")
	}
	return []SupplierLink{{ID: 7, SupplierID: 1, SupplierName: "PT Tepung", SupplierActive: true, IsPreferred: true}}, nil
}

func (f *fakeStore) AddItemSupplier(_ context.Context, itemID int64, in SupplierLinkInput, createdBy int64) error {
	f.writes++
	f.gotLink, f.gotCreatedBy = in, createdBy
	switch {
	case !exists(itemID):
		return notFound("item")
	case in.SupplierID == 3:
		return invalid("the supplier is inactive; choose an active one")
	case in.SupplierID == 1 && itemID == 1:
		return conflict("the supplier is already linked to this item")
	}
	return nil
}

func (f *fakeStore) UpdateItemSupplier(_ context.Context, itemID, linkID int64, in SupplierLinkInput) error {
	f.writes++
	f.gotLink = in
	if itemID != 1 || linkID != 7 {
		return notFound("supplier link")
	}
	return nil
}

func (f *fakeStore) RemoveItemSupplier(_ context.Context, itemID, linkID int64) error {
	f.writes++
	if itemID != 1 || linkID != 7 {
		return notFound("supplier link")
	}
	return nil
}

func (f *fakeStore) ListSupplierItems(_ context.Context, supplierID int64) ([]SuppliedItem, error) {
	if !exists(supplierID) {
		return nil, notFound("supplier")
	}
	return []SuppliedItem{{LinkID: 7, ItemID: 1, SKU: "FLR-001", Name: "Flour", ItemActive: true, IsPreferred: true}}, nil
}

func newTestRouter(t *testing.T) (*gin.Engine, *fakeStore, *auth.TokenManager) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	tokens := auth.NewTokenManager([]byte("test-secret-that-is-at-least-32-bytes!!"), 15*time.Minute)
	store := &fakeStore{}
	r := gin.New()
	r.Use(requestid.Middleware())
	NewHandler(&Service{store: store}).RegisterRoutes(r.Group("", auth.RequireAuth(tokens)))
	return r, store, tokens
}

func call(r *gin.Engine, token, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func rootToken(t *testing.T, tokens *auth.TokenManager) string {
	t.Helper()
	tok, _, err := tokens.Issue(1, 2, auth.Grants{Roles: []string{auth.RoleSuperAdmin}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

const (
	unitBody     = `{"code":"g","name":"Gram","dimension":"mass","to_base":"1"}`
	itemBody     = `{"sku":"brd-002","name":"Rye Bread","item_type":"finished_good","base_unit_id":2,"is_sellable":true,"selling_price":"18000"}`
	itemPutBody  = `{"sku":"BRD-002","name":"Rye Bread","item_type":"finished_good","base_unit_id":2,"is_sellable":false,"is_active":false}`
	supplierBody = `{"code":"GUL","name":"PT Gula"}`
)

func TestEachRouteNeedsItsPermission(t *testing.T) {
	r, store, tokens := newTestRouter(t)
	reader, _, _ := tokens.Issue(5, 1, auth.Grants{Permissions: []string{"suppliers.read", "units.read", "item_categories.read", "items.read"}}, time.Now())
	nobody, _, _ := tokens.Issue(6, 2, auth.Grants{Roles: []string{"staff"}}, time.Now())
	itemEditor, _, _ := tokens.Issue(7, 3, auth.Grants{Permissions: []string{"items.read", "items.create", "items.update"}}, time.Now())

	tests := []struct {
		name, token, method, path, body string
		want                            int
	}{
		{"reader lists suppliers", reader, "GET", "/suppliers", "", 200},
		{"reader gets supplier", reader, "GET", "/suppliers/1", "", 200},
		{"reader lists units", reader, "GET", "/units", "", 200},
		{"reader lists categories", reader, "GET", "/item-categories", "", 200},
		{"reader lists items", reader, "GET", "/items", "", 200},
		{"reader gets item options", reader, "GET", "/items/options", "", 200},
		{"reader can't create supplier", reader, "POST", "/suppliers", supplierBody, 403},
		{"reader can't update unit", reader, "PUT", "/units/2", `{"code":"g","name":"G","dimension":"mass","to_base":1,"is_active":true}`, 403},
		{"reader can't delete category", reader, "DELETE", "/item-categories/2", "", 403},
		{"reader can't create item", reader, "POST", "/items", itemBody, 403},
		{"reader can't delete item", reader, "DELETE", "/items/2", "", 403},
		{"no permission can't list suppliers", nobody, "GET", "/suppliers", "", 403},
		{"no permission can't list units", nobody, "GET", "/units", "", 403},
		{"no permission can't list categories", nobody, "GET", "/item-categories", "", 403},
		{"no permission can't list items", nobody, "GET", "/items", "", 403},
		{"no permission can't get item options", nobody, "GET", "/items/options", "", 403},
		{"item editor gets options without units.read", itemEditor, "GET", "/items/options", "", 200},
		{"item editor creates item", itemEditor, "POST", "/items", itemBody, 201},
		{"item editor can't list units", itemEditor, "GET", "/units", "", 403},
		{"item editor can't delete item", itemEditor, "DELETE", "/items/2", "", 403},
		{"item editor links a supplier", itemEditor, "POST", "/items/2/suppliers", `{"supplier_id":1,"is_preferred":false}`, 201},
		{"item editor removes a link", itemEditor, "DELETE", "/items/1/suppliers/7", "", 204},
		{"item editor can't list supplier's items", itemEditor, "GET", "/suppliers/1/items", "", 403},
		{"reader lists item suppliers", reader, "GET", "/items/1/suppliers", "", 200},
		{"reader lists supplier items", reader, "GET", "/suppliers/1/items", "", 200},
		{"reader can't link a supplier", reader, "POST", "/items/2/suppliers", `{"supplier_id":1,"is_preferred":false}`, 403},
		{"reader can't change a link", reader, "PUT", "/items/1/suppliers/7", `{"is_preferred":true}`, 403},
		{"reader can't remove a link", reader, "DELETE", "/items/1/suppliers/7", "", 403},
		{"no token", "nope", "GET", "/items", "", 401},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := store.writes
			w := call(r, tt.token, tt.method, tt.path, tt.body)
			if w.Code != tt.want {
				t.Fatalf("status = %d, want %d (body %s)", w.Code, tt.want, w.Body)
			}
			if tt.want >= 400 && store.writes != before {
				t.Error("a refused request wrote to the store")
			}
		})
	}
}

func TestInventoryRules(t *testing.T) {
	r, _, tokens := newTestRouter(t)
	root := rootToken(t, tokens)
	long := strings.Repeat("a", 101)

	tests := []struct {
		name, method, path, body string
		want                     int
		wantError                string // substring of the error message
	}{
		// Suppliers
		{"create supplier", "POST", "/suppliers", `{"code":"GUL","name":"PT Gula","phone":"+62 21-555 (123)","email":"sales@gula.co.id","address":"Jl. Manis 1"}`, 201, ""},
		{"create supplier blank name", "POST", "/suppliers", `{"code":"GUL","name":"  "}`, 400, "name is required"},
		{"create supplier long name", "POST", "/suppliers", `{"code":"GUL","name":"` + long + `"}`, 400, "at most 100"},
		{"create supplier bad phone", "POST", "/suppliers", `{"code":"GUL","name":"X","phone":"call me"}`, 400, "phone"},
		{"create supplier bad email", "POST", "/suppliers", `{"code":"GUL","name":"X","email":"not-an-email"}`, 400, "email"},
		{"create supplier email with name", "POST", "/suppliers", `{"code":"GUL","name":"X","email":"Bob <bob@x.com>"}`, 400, "email"},
		{"create supplier with PIC and notes", "POST", "/suppliers", `{"code":"GUL","name":"PT Gula","contact_name":"Budi","contact_phone":"0812-3456","notes":"Delivers Mon and Thu"}`, 201, ""},
		{"create supplier long PIC name", "POST", "/suppliers", `{"code":"GUL","name":"X","contact_name":"` + long + `"}`, 400, "contact_name"},
		{"create supplier bad PIC phone", "POST", "/suppliers", `{"code":"GUL","name":"X","contact_phone":"ask Budi"}`, 400, "contact_phone"},
		{"create supplier long notes", "POST", "/suppliers", `{"code":"GUL","name":"X","notes":"` + strings.Repeat("n", 1001) + `"}`, 400, "notes"},
		{"create supplier duplicate code", "POST", "/suppliers", `{"code":"tpg","name":"PT Tepung 2"}`, 409, "already exists"},
		{"create supplier without code", "POST", "/suppliers", `{"name":"PT Gula"}`, 400, "code and name"},
		{"create supplier bad code", "POST", "/suppliers", `{"code":"P","name":"PT Gula"}`, 400, "2 to 20"},
		{"update supplier without code", "PUT", "/suppliers/2", `{"name":"PT Gula","is_active":true}`, 400, "code"},
		{"update supplier without is_active", "PUT", "/suppliers/2", supplierBody, 400, "is_active"},
		{"list supplier items", "GET", "/suppliers/1/items", "", 200, ""},
		{"list items of missing supplier", "GET", "/suppliers/99/items", "", 404, "supplier not found"},
		{"update missing supplier", "PUT", "/suppliers/99", `{"code":"XX","name":"X","is_active":true}`, 404, "supplier not found"},
		{"delete supplier", "DELETE", "/suppliers/2", "", 204, ""},
		{"get supplier bad id", "GET", "/suppliers/abc", "", 400, "positive number"},

		// Units
		{"create unit", "POST", "/units", unitBody, 201, ""},
		{"create unit number to_base", "POST", "/units", `{"code":"l","name":"Liter","dimension":"volume","to_base":1000}`, 201, ""},
		{"create unit duplicate", "POST", "/units", `{"code":"KG","name":"Kilogram","dimension":"mass","to_base":"1000"}`, 409, "already exists"},
		{"create unit bad code", "POST", "/units", `{"code":"1kg","name":"X","dimension":"mass","to_base":"1"}`, 400, "lowercase"},
		{"create unit bad dimension", "POST", "/units", `{"code":"m","name":"Meter","dimension":"length","to_base":"1"}`, 400, "mass, volume, count"},
		{"create unit zero to_base", "POST", "/units", `{"code":"z","name":"Z","dimension":"mass","to_base":"0.000"}`, 400, "greater than 0"},
		{"create unit negative to_base", "POST", "/units", `{"code":"z","name":"Z","dimension":"mass","to_base":-1}`, 400, "greater than 0"},
		{"create unit to_base too precise", "POST", "/units", `{"code":"z","name":"Z","dimension":"mass","to_base":"0.0000001"}`, 400, "6 decimal places"},
		{"create unit to_base too big", "POST", "/units", `{"code":"z","name":"Z","dimension":"mass","to_base":"1234567890123"}`, 400, "12 digits"},
		{"create unit to_base not a number", "POST", "/units", `{"code":"z","name":"Z","dimension":"mass","to_base":"lots"}`, 400, "to_base must be a number"},
		{"create unit null to_base", "POST", "/units", `{"code":"z","name":"Z","dimension":"mass","to_base":null}`, 400, "to_base"},
		{"create unit missing to_base", "POST", "/units", `{"code":"z","name":"Z","dimension":"mass"}`, 400, "to_base"},
		{"update unit in use, same to_base", "PUT", "/units/1", `{"code":"kg","name":"Kilo","dimension":"mass","to_base":"1000","is_active":false}`, 200, ""},
		{"update unit in use, new to_base", "PUT", "/units/1", `{"code":"kg","name":"Kilo","dimension":"mass","to_base":"999","is_active":true}`, 409, "can't change"},
		{"update unit without is_active", "PUT", "/units/2", unitBody, 400, "is_active"},
		{"delete used unit", "DELETE", "/units/1", "", 409, "inactive instead"},
		{"delete unit", "DELETE", "/units/2", "", 204, ""},
		{"delete missing unit", "DELETE", "/units/99", "", 404, "unit not found"},

		// Item categories
		{"create category", "POST", "/item-categories", `{"code":"pst","name":"Pastry"}`, 201, ""},
		{"create category duplicate name", "POST", "/item-categories", `{"code":"BR2","name":" Bread "}`, 409, "named"},
		{"create category duplicate code", "POST", "/item-categories", `{"code":"brd","name":"Buns"}`, 409, "code"},
		{"create category without code", "POST", "/item-categories", `{"name":"Pastry"}`, 400, "code and name"},
		{"create category bad code", "POST", "/item-categories", `{"code":"B","name":"Pastry"}`, 400, "2 to 20"},
		{"create category code with space", "POST", "/item-categories", `{"code":"BR D","name":"Pastry"}`, 400, "letters, digits"},
		{"create category blank", "POST", "/item-categories", `{"code":"X1","name":" "}`, 400, "name is required"},
		{"update category", "PUT", "/item-categories/2", `{"code":"CAK","name":"Cakes","is_active":false}`, 200, ""},
		{"update category without code", "PUT", "/item-categories/2", `{"name":"Cakes","is_active":false}`, 400, "code"},
		{"update category without is_active", "PUT", "/item-categories/2", `{"code":"CAK","name":"Cakes"}`, 400, "is_active"},
		{"get missing category", "GET", "/item-categories/99", "", 404, "item category not found"},
		{"delete used category", "DELETE", "/item-categories/1", "", 409, "inactive instead"},

		// Items
		{"create item", "POST", "/items", itemBody, 201, ""},
		{"create item duplicate sku", "POST", "/items", `{"sku":"flr-001","name":"Flour","item_type":"raw_material","base_unit_id":1,"is_sellable":false}`, 409, "already exists"},
		{"create item bad sku", "POST", "/items", `{"sku":"FLR 001","name":"Flour","item_type":"raw_material","base_unit_id":1,"is_sellable":false}`, 400, "sku"},
		{"create item bad type", "POST", "/items", `{"sku":"X1","name":"X","item_type":"tool","base_unit_id":1,"is_sellable":false}`, 400, "item_type"},
		{"create item without is_sellable", "POST", "/items", `{"sku":"X1","name":"X","item_type":"packaging","base_unit_id":1}`, 400, "is_sellable"},
		{"create item without unit", "POST", "/items", `{"sku":"X1","name":"X","item_type":"packaging","is_sellable":false}`, 400, "base_unit_id"},
		{"create sellable item without price", "POST", "/items", `{"sku":"X1","name":"X","item_type":"finished_good","base_unit_id":1,"is_sellable":true}`, 400, "selling_price is required"},
		{"create item negative price", "POST", "/items", `{"sku":"X1","name":"X","item_type":"finished_good","base_unit_id":1,"is_sellable":true,"selling_price":-5}`, 400, "selling_price"},
		{"create item price 3 decimals", "POST", "/items", `{"sku":"X1","name":"X","item_type":"finished_good","base_unit_id":1,"is_sellable":true,"selling_price":"1.005"}`, 400, "2 decimal places"},
		{"create item free price 0", "POST", "/items", `{"sku":"X1","name":"X","item_type":"finished_good","base_unit_id":1,"is_sellable":true,"selling_price":0}`, 201, ""},
		{"create item bad category", "POST", "/items", `{"sku":"X1","name":"X","item_type":"packaging","base_unit_id":1,"is_sellable":false,"category_id":0}`, 400, "category_id"},
		{"create item shelf life 0", "POST", "/items", `{"sku":"X1","name":"X","item_type":"packaging","base_unit_id":1,"is_sellable":false,"shelf_life_days":0}`, 400, "shelf_life_days"},
		{"create item reorder too precise", "POST", "/items", `{"sku":"X1","name":"X","item_type":"packaging","base_unit_id":1,"is_sellable":false,"reorder_level":"1.00001"}`, 400, "4 decimal places"},
		{"create item price as text", "POST", "/items", `{"sku":"X1","name":"X","item_type":"packaging","base_unit_id":1,"is_sellable":false,"selling_price":"cheap"}`, 400, "selling_price must be a number"},
		{"create item price as bool", "POST", "/items", `{"sku":"X1","name":"X","item_type":"packaging","base_unit_id":1,"is_sellable":false,"selling_price":true}`, 400, "decimals must be numbers"},
		{"create item null price", "POST", "/items", `{"sku":"X1","name":"X","item_type":"packaging","base_unit_id":1,"is_sellable":false,"selling_price":null,"reorder_level":5}`, 201, ""},
		{"update item", "PUT", "/items/2", itemPutBody, 200, ""},
		{"update item without is_active", "PUT", "/items/2", itemBody, 400, "is_active"},
		{"update missing item", "PUT", "/items/99", itemPutBody, 404, "item not found"},
		{"get item", "GET", "/items/1", "", 200, ""},
		{"delete used item", "DELETE", "/items/1", "", 409, "inactive instead"},
		{"delete item", "DELETE", "/items/2", "", 204, ""},

		// Item suppliers
		{"list item suppliers", "GET", "/items/1/suppliers", "", 200, ""},
		{"list suppliers of missing item", "GET", "/items/99/suppliers", "", 404, "item not found"},
		{"add item supplier", "POST", "/items/2/suppliers", `{"supplier_id":1,"supplier_sku":"TPG-9","is_preferred":true}`, 201, ""},
		{"add item supplier twice", "POST", "/items/1/suppliers", `{"supplier_id":1,"is_preferred":false}`, 409, "already linked"},
		{"add inactive supplier", "POST", "/items/2/suppliers", `{"supplier_id":3,"is_preferred":false}`, 400, "inactive"},
		{"add supplier without id", "POST", "/items/2/suppliers", `{"is_preferred":false}`, 400, "supplier_id"},
		{"add supplier without is_preferred", "POST", "/items/2/suppliers", `{"supplier_id":1}`, 400, "is_preferred"},
		{"add supplier long sku", "POST", "/items/2/suppliers", `{"supplier_id":1,"is_preferred":false,"supplier_sku":"` + strings.Repeat("s", 51) + `"}`, 400, "supplier_sku"},
		{"add supplier to missing item", "POST", "/items/99/suppliers", `{"supplier_id":1,"is_preferred":false}`, 404, "item not found"},
		{"update item supplier", "PUT", "/items/1/suppliers/7", `{"is_preferred":false,"note":"backup"}`, 200, ""},
		{"update link of another item", "PUT", "/items/2/suppliers/7", `{"is_preferred":false}`, 404, "supplier link not found"},
		{"update link bad id", "PUT", "/items/1/suppliers/x", `{"is_preferred":false}`, 400, "linkId"},
		{"remove item supplier", "DELETE", "/items/1/suppliers/7", "", 204, ""},
		{"remove missing link", "DELETE", "/items/1/suppliers/8", "", 404, "supplier link not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := call(r, root, tt.method, tt.path, tt.body)
			if w.Code != tt.want {
				t.Fatalf("status = %d, want %d (body %s)", w.Code, tt.want, w.Body)
			}
			if tt.wantError == "" {
				return
			}
			var body struct {
				Error     string `json:"error"`
				RequestID string `json:"request_id"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if !strings.Contains(body.Error, tt.wantError) || body.RequestID == "" {
				t.Errorf("body = %s, want error containing %q and a request_id", w.Body, tt.wantError)
			}
		})
	}
}

func TestInventoryWritesCleanInput(t *testing.T) {
	r, store, tokens := newTestRouter(t)
	root := rootToken(t, tokens)

	// New suppliers are active; text is trimmed.
	w := call(r, root, "POST", "/suppliers", `{"code":" gul-1 ","name":" PT Gula ","phone":" 021-555 ","email":" a@b.co ","address":"  ","contact_name":" Budi ","contact_phone":" 0812 ","notes":" Mon/Thu "}`)
	if w.Code != 201 {
		t.Fatalf("supplier: status %d: %s", w.Code, w.Body)
	}
	if got, want := store.gotSupplier, (SupplierInput{Code: "GUL-1", Name: "PT Gula", Phone: "021-555", Email: "a@b.co", ContactName: "Budi", ContactPhone: "0812", Notes: "Mon/Thu", IsActive: true}); got != want {
		t.Errorf("supplier = %+v, want %+v", got, want)
	}
	var sup map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &sup)
	if sup["contact_name"] != "Budi" || sup["notes"] != "Mon/Thu" {
		t.Errorf("supplier response = %s", w.Body)
	}

	// Category codes are upper-cased.
	w = call(r, root, "POST", "/item-categories", `{"code":" pst-1 ","name":" Pastry "}`)
	if got, want := store.gotCategory, (CategoryInput{Code: "PST-1", Name: "Pastry", IsActive: true}); w.Code != 201 || got != want {
		t.Errorf("category: status %d, %+v, want %+v", w.Code, got, want)
	}

	// Supplier links: trimmed, and the caller is recorded as created_by.
	w = call(r, root, "POST", "/items/2/suppliers", `{"supplier_id":1,"supplier_sku":" TPG-9 ","is_preferred":true,"note":" main "}`)
	if w.Code != 201 {
		t.Fatalf("link: status %d: %s", w.Code, w.Body)
	}
	if got, want := store.gotLink, (SupplierLinkInput{SupplierID: 1, SupplierSKU: "TPG-9", IsPreferred: true, Note: "main"}); got != want || store.gotCreatedBy != 1 {
		t.Errorf("link = %+v (by %d), want %+v (by 1)", got, store.gotCreatedBy, want)
	}
	var links map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &links)
	if list, ok := links["suppliers"].([]any); !ok || len(list) != 1 || links["request_id"] == "" {
		t.Errorf("link response = %s, want the item's supplier list", w.Body)
	}

	// Unit codes are lower-cased; to_base loses leading zeros; new units are active.
	w = call(r, root, "POST", "/units", `{"code":" PCS ","name":" Pieces ","dimension":"count","to_base":"001"}`)
	if w.Code != 201 {
		t.Fatalf("unit: status %d: %s", w.Code, w.Body)
	}
	if got, want := store.gotUnit, (UnitInput{Code: "pcs", Name: "Pieces", Dimension: "count", ToBase: "1", IsActive: true}); got != want {
		t.Errorf("unit = %+v, want %+v", got, want)
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body["to_base"] != "1.000000" || body["request_id"] == "" {
		t.Errorf("unit response = %s, want to_base as a string and a request_id", w.Body)
	}

	// SKUs are upper-cased; decimals pass through as text; new items are active.
	w = call(r, root, "POST", "/items", `{"sku":" brd-002 ","name":" Rye ","item_type":"finished_good","category_id":2,"base_unit_id":2,"is_sellable":true,"selling_price":18000.5,"shelf_life_days":3,"reorder_level":"0.5","tax_rate_code":" VAT "}`)
	if w.Code != 201 {
		t.Fatalf("item: status %d: %s", w.Code, w.Body)
	}
	got := store.gotItem
	if got.SKU != "BRD-002" || got.Name != "Rye" || !got.IsActive || !got.IsSellable || got.TaxRateCode != "VAT" ||
		got.CategoryID == nil || *got.CategoryID != 2 || got.BaseUnitID != 2 ||
		got.SellingPrice == nil || *got.SellingPrice != "18000.5" ||
		got.ShelfLifeDays == nil || *got.ShelfLifeDays != 3 ||
		got.ReorderLevel == nil || *got.ReorderLevel != "0.5" {
		t.Errorf("item = %+v", got)
	}
	body = nil
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body["selling_price"] != "18000.5" || body["in_use"] != false || body["request_id"] == "" {
		t.Errorf("item response = %s", w.Body)
	}

	// PUT without category, price or reorder level clears them.
	w = call(r, root, "PUT", "/items/2", itemPutBody)
	if w.Code != 200 {
		t.Fatalf("item put: status %d: %s", w.Code, w.Body)
	}
	if got := store.gotItem; got.CategoryID != nil || got.SellingPrice != nil || got.ReorderLevel != nil || got.IsActive {
		t.Errorf("item after put = %+v", got)
	}

	// Lists are wrapped and carry request_id; /items/options isn't read as an id.
	for path, key := range map[string]string{
		"/suppliers": "suppliers", "/units": "units", "/item-categories": "item_categories",
		"/items": "items", "/items/options": "suppliers",
		"/items/1/suppliers": "suppliers", "/suppliers/1/items": "items",
	} {
		w = call(r, root, "GET", path, "")
		body = nil
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if _, ok := body[key].([]any); !ok || w.Code != 200 || body["request_id"] == "" {
			t.Errorf("GET %s = %d %s, want %q and request_id", path, w.Code, w.Body, key)
		}
	}
}

func TestDecimalRule(t *testing.T) {
	r := decimalRule{field: "x", intDigits: 3, scale: 2}
	for in, want := range map[string]string{"0": "0", "000.50": "0.50", "999.99": "999.99", "007": "7", " 12.5 ": "12.5"} {
		if got, err := r.clean(in); err != nil || got != want {
			t.Errorf("clean(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", ".5", "5.", "-1", "1e3", "1000", "1.234", "1,5"} {
		if _, err := r.clean(in); err == nil {
			t.Errorf("clean(%q) passed, want an error", in)
		}
	}
	positive := decimalRule{field: "x", intDigits: 3, scale: 2, positive: true}
	if _, err := positive.clean("0.00"); err == nil {
		t.Error("positive rule accepted 0.00")
	}
}
