package inventory

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"bakery-golang/internal/apierror"
	"bakery-golang/internal/auth"
	"bakery-golang/internal/requestid"
)

// Permission resources, as listed in auth.Resources.
const (
	resourceSuppliers  = "suppliers"
	resourceUnits      = "units"
	resourceCategories = "item_categories"
	resourceItems      = "items"
)

// Handler is the HTTP layer for /suppliers, /units, /item-categories and /items.
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// RegisterRoutes adds the endpoints to rg, each behind its own permission.
// rg must already require a logged-in user (auth.RequireAuth).
func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	can := auth.RequirePermission

	suppliers := rg.Group("/suppliers")
	suppliers.GET("", can(resourceSuppliers, auth.ActionRead), h.listSuppliers)
	suppliers.POST("", can(resourceSuppliers, auth.ActionCreate), h.createSupplier)
	suppliers.GET("/:id", can(resourceSuppliers, auth.ActionRead), h.getSupplier)
	suppliers.PUT("/:id", can(resourceSuppliers, auth.ActionUpdate), h.updateSupplier)
	suppliers.DELETE("/:id", can(resourceSuppliers, auth.ActionDelete), h.deleteSupplier)
	suppliers.GET("/:id/items", can(resourceSuppliers, auth.ActionRead), h.listSupplierItems)

	units := rg.Group("/units")
	units.GET("", can(resourceUnits, auth.ActionRead), h.listUnits)
	units.POST("", can(resourceUnits, auth.ActionCreate), h.createUnit)
	units.GET("/:id", can(resourceUnits, auth.ActionRead), h.getUnit)
	units.PUT("/:id", can(resourceUnits, auth.ActionUpdate), h.updateUnit)
	units.DELETE("/:id", can(resourceUnits, auth.ActionDelete), h.deleteUnit)

	categories := rg.Group("/item-categories")
	categories.GET("", can(resourceCategories, auth.ActionRead), h.listCategories)
	categories.POST("", can(resourceCategories, auth.ActionCreate), h.createCategory)
	categories.GET("/:id", can(resourceCategories, auth.ActionRead), h.getCategory)
	categories.PUT("/:id", can(resourceCategories, auth.ActionUpdate), h.updateCategory)
	categories.DELETE("/:id", can(resourceCategories, auth.ActionDelete), h.deleteCategory)

	items := rg.Group("/items")
	items.GET("", can(resourceItems, auth.ActionRead), h.listItems)
	items.POST("", can(resourceItems, auth.ActionCreate), h.createItem)
	// The unit, category and supplier choices for the item pages, behind
	// items.read so item editors don't also need units.read and so on.
	items.GET("/options", can(resourceItems, auth.ActionRead), h.itemOptions)
	items.GET("/:id", can(resourceItems, auth.ActionRead), h.getItem)
	items.PUT("/:id", can(resourceItems, auth.ActionUpdate), h.updateItem)
	items.DELETE("/:id", can(resourceItems, auth.ActionDelete), h.deleteItem)

	// Which suppliers an item can be bought from. The links are part of the
	// item, so changing them needs items.update.
	items.GET("/:id/suppliers", can(resourceItems, auth.ActionRead), h.listItemSuppliers)
	items.POST("/:id/suppliers", can(resourceItems, auth.ActionUpdate), h.addItemSupplier)
	items.PUT("/:id/suppliers/:linkId", can(resourceItems, auth.ActionUpdate), h.updateItemSupplier)
	items.DELETE("/:id/suppliers/:linkId", can(resourceItems, auth.ActionUpdate), h.removeItemSupplier)
}

// Request bodies. PUT replaces every editable field; is_active is a pointer
// so a forgotten field is a 400 instead of silently deactivating. Decimals
// accept both 1000 and "1000" (see decimal).
type (
	// supplierRequest is the body of POST /suppliers and PUT /suppliers/:id.
	// On PUT a missing or "" optional field clears it, and is_active is required.
	supplierRequest struct {
		Code         string `json:"code" binding:"required"`
		Name         string `json:"name" binding:"required"`
		Phone        string `json:"phone"`
		Email        string `json:"email"`
		Address      string `json:"address"`
		ContactName  string `json:"contact_name"`
		ContactPhone string `json:"contact_phone"`
		Notes        string `json:"notes"`
		IsActive     *bool  `json:"is_active"`
	}
	// supplierLinkRequest is the body of POST /items/:id/suppliers
	// (supplier_id required) and PUT /items/:id/suppliers/:linkId (supplier_id
	// ignored). On PUT a missing supplier_sku or note clears it.
	supplierLinkRequest struct {
		SupplierID  int64  `json:"supplier_id"`
		SupplierSKU string `json:"supplier_sku"`
		IsPreferred *bool  `json:"is_preferred" binding:"required"`
		Note        string `json:"note"`
	}
	createUnitRequest struct {
		Code      string  `json:"code" binding:"required"`
		Name      string  `json:"name" binding:"required"`
		Dimension string  `json:"dimension" binding:"required"`
		ToBase    decimal `json:"to_base" binding:"required"`
	}
	updateUnitRequest struct {
		Code      string  `json:"code" binding:"required"`
		Name      string  `json:"name" binding:"required"`
		Dimension string  `json:"dimension" binding:"required"`
		ToBase    decimal `json:"to_base" binding:"required"`
		IsActive  *bool   `json:"is_active" binding:"required"`
	}
	createCategoryRequest struct {
		Code string `json:"code" binding:"required"`
		Name string `json:"name" binding:"required"`
	}
	updateCategoryRequest struct {
		Code     string `json:"code" binding:"required"`
		Name     string `json:"name" binding:"required"`
		IsActive *bool  `json:"is_active" binding:"required"`
	}
	// itemRequest is the body of POST /items and PUT /items/:id. is_active is
	// required on PUT only (new items are active).
	itemRequest struct {
		SKU           string   `json:"sku" binding:"required"`
		Name          string   `json:"name" binding:"required"`
		ItemType      string   `json:"item_type" binding:"required"`
		CategoryID    *int64   `json:"category_id"` // null or missing: no category
		BaseUnitID    int64    `json:"base_unit_id" binding:"required"`
		IsSellable    *bool    `json:"is_sellable" binding:"required"`
		SellingPrice  *decimal `json:"selling_price"` // required when is_sellable
		TaxRateCode   string   `json:"tax_rate_code"`
		ShelfLifeDays *int     `json:"shelf_life_days"`
		ReorderLevel  *decimal `json:"reorder_level"`
		IsActive      *bool    `json:"is_active"`
	}
)

func (r supplierRequest) input() SupplierInput {
	in := SupplierInput{
		Code: r.Code, Name: r.Name, Phone: r.Phone, Email: r.Email, Address: r.Address,
		ContactName: r.ContactName, ContactPhone: r.ContactPhone, Notes: r.Notes,
	}
	if r.IsActive != nil {
		in.IsActive = *r.IsActive
	}
	return in
}

func (r supplierLinkRequest) input() SupplierLinkInput {
	return SupplierLinkInput{
		SupplierID: r.SupplierID, SupplierSKU: r.SupplierSKU, IsPreferred: *r.IsPreferred, Note: r.Note,
	}
}

func (r itemRequest) input() ItemInput {
	in := ItemInput{
		SKU:           r.SKU,
		Name:          r.Name,
		ItemType:      r.ItemType,
		CategoryID:    r.CategoryID,
		BaseUnitID:    r.BaseUnitID,
		IsSellable:    *r.IsSellable,
		SellingPrice:  decimalString(r.SellingPrice),
		TaxRateCode:   r.TaxRateCode,
		ShelfLifeDays: r.ShelfLifeDays,
		ReorderLevel:  decimalString(r.ReorderLevel),
	}
	if r.IsActive != nil {
		in.IsActive = *r.IsActive
	}
	return in
}

// decimal is a decimal field in a request body. It accepts a JSON number
// (1000) or a string ("1000"); the service checks the text, so a bad value
// gets a message naming the field.
type decimal string

func (d *decimal) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*d = decimal(s)
		return nil
	}
	var n json.Number // a number literal, or null (left empty)
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*d = decimal(n)
	return nil
}

func decimalString(d *decimal) *string {
	if d == nil {
		return nil
	}
	s := string(*d)
	return &s
}

// Response bodies carry request_id next to their fields.
type (
	suppliersResponse struct {
		Suppliers []Supplier `json:"suppliers"`
		RequestID string     `json:"request_id"`
	}
	supplierResponse struct {
		Supplier
		RequestID string `json:"request_id"`
	}
	unitsResponse struct {
		Units     []Unit `json:"units"`
		RequestID string `json:"request_id"`
	}
	unitResponse struct {
		Unit
		RequestID string `json:"request_id"`
	}
	categoriesResponse struct {
		Categories []Category `json:"item_categories"`
		RequestID  string     `json:"request_id"`
	}
	categoryResponse struct {
		Category
		RequestID string `json:"request_id"`
	}
	itemsResponse struct {
		Items     []Item `json:"items"`
		RequestID string `json:"request_id"`
	}
	itemResponse struct {
		ItemDetail
		RequestID string `json:"request_id"`
	}
	itemOptionsResponse struct {
		ItemOptions
		RequestID string `json:"request_id"`
	}
	itemSuppliersResponse struct {
		Suppliers []SupplierLink `json:"suppliers"`
		RequestID string         `json:"request_id"`
	}
	supplierItemsResponse struct {
		Items     []SuppliedItem `json:"items"`
		RequestID string         `json:"request_id"`
	}
)

// ---- Suppliers ----

// GET /suppliers
func (h *Handler) listSuppliers(c *gin.Context) {
	list, err := h.svc.ListSuppliers(c.Request.Context())
	if err != nil {
		fail(c, "list suppliers", err)
		return
	}
	c.JSON(http.StatusOK, suppliersResponse{Suppliers: list, RequestID: reqID(c)})
}

// GET /suppliers/:id
func (h *Handler) getSupplier(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	s, err := h.svc.GetSupplier(c.Request.Context(), id)
	if err != nil {
		fail(c, "get supplier", err)
		return
	}
	c.JSON(http.StatusOK, supplierResponse{Supplier: s, RequestID: reqID(c)})
}

// POST /suppliers  {"code", "name", "phone"?, "email"?, "address"?, "contact_name"?, "contact_phone"?, "notes"?}  -> 201 supplier
func (h *Handler) createSupplier(c *gin.Context) {
	var req supplierRequest
	if !bind(c, &req, "code and name are required") {
		return
	}
	s, err := h.svc.CreateSupplier(c.Request.Context(), req.input())
	if err != nil {
		fail(c, "create supplier", err)
		return
	}
	c.JSON(http.StatusCreated, supplierResponse{Supplier: s, RequestID: reqID(c)})
}

// PUT /suppliers/:id  {the POST fields, "is_active"}
func (h *Handler) updateSupplier(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req supplierRequest
	if !bind(c, &req, "code, name and is_active are required") {
		return
	}
	if req.IsActive == nil {
		apierror.Abort(c, http.StatusBadRequest, "code, name and is_active are required")
		return
	}
	s, err := h.svc.UpdateSupplier(c.Request.Context(), id, req.input())
	if err != nil {
		fail(c, "update supplier", err)
		return
	}
	c.JSON(http.StatusOK, supplierResponse{Supplier: s, RequestID: reqID(c)})
}

// DELETE /suppliers/:id  -> 204; 409 while linked to items
func (h *Handler) deleteSupplier(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := h.svc.DeleteSupplier(c.Request.Context(), id); err != nil {
		fail(c, "delete supplier", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// GET /suppliers/:id/items
func (h *Handler) listSupplierItems(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	list, err := h.svc.ListSupplierItems(c.Request.Context(), id)
	if err != nil {
		fail(c, "list supplier items", err)
		return
	}
	c.JSON(http.StatusOK, supplierItemsResponse{Items: list, RequestID: reqID(c)})
}

// ---- Units ----

// GET /units
func (h *Handler) listUnits(c *gin.Context) {
	list, err := h.svc.ListUnits(c.Request.Context())
	if err != nil {
		fail(c, "list units", err)
		return
	}
	c.JSON(http.StatusOK, unitsResponse{Units: list, RequestID: reqID(c)})
}

// GET /units/:id
func (h *Handler) getUnit(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	u, err := h.svc.GetUnit(c.Request.Context(), id)
	if err != nil {
		fail(c, "get unit", err)
		return
	}
	c.JSON(http.StatusOK, unitResponse{Unit: u, RequestID: reqID(c)})
}

// POST /units  {"code": "kg", "name": "Kilogram", "dimension": "mass", "to_base": "1000"}  -> 201 unit
func (h *Handler) createUnit(c *gin.Context) {
	var req createUnitRequest
	if !bind(c, &req, "code, name, dimension and to_base (a number) are required") {
		return
	}
	u, err := h.svc.CreateUnit(c.Request.Context(), UnitInput{
		Code: req.Code, Name: req.Name, Dimension: req.Dimension, ToBase: string(req.ToBase),
	})
	if err != nil {
		fail(c, "create unit", err)
		return
	}
	c.JSON(http.StatusCreated, unitResponse{Unit: u, RequestID: reqID(c)})
}

// PUT /units/:id  {"code", "name", "dimension", "to_base", "is_active"}
func (h *Handler) updateUnit(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req updateUnitRequest
	if !bind(c, &req, "code, name, dimension, to_base (a number) and is_active are required") {
		return
	}
	u, err := h.svc.UpdateUnit(c.Request.Context(), id, UnitInput{
		Code: req.Code, Name: req.Name, Dimension: req.Dimension, ToBase: string(req.ToBase), IsActive: *req.IsActive,
	})
	if err != nil {
		fail(c, "update unit", err)
		return
	}
	c.JSON(http.StatusOK, unitResponse{Unit: u, RequestID: reqID(c)})
}

// DELETE /units/:id  -> 204; 409 while items use it
func (h *Handler) deleteUnit(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := h.svc.DeleteUnit(c.Request.Context(), id); err != nil {
		fail(c, "delete unit", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ---- Item categories ----

// GET /item-categories
func (h *Handler) listCategories(c *gin.Context) {
	list, err := h.svc.ListCategories(c.Request.Context())
	if err != nil {
		fail(c, "list item categories", err)
		return
	}
	c.JSON(http.StatusOK, categoriesResponse{Categories: list, RequestID: reqID(c)})
}

// GET /item-categories/:id
func (h *Handler) getCategory(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	cat, err := h.svc.GetCategory(c.Request.Context(), id)
	if err != nil {
		fail(c, "get item category", err)
		return
	}
	c.JSON(http.StatusOK, categoryResponse{Category: cat, RequestID: reqID(c)})
}

// POST /item-categories  {"code": "BRD", "name": "Bread"}  -> 201 category
func (h *Handler) createCategory(c *gin.Context) {
	var req createCategoryRequest
	if !bind(c, &req, "code and name are required") {
		return
	}
	cat, err := h.svc.CreateCategory(c.Request.Context(), CategoryInput{Code: req.Code, Name: req.Name})
	if err != nil {
		fail(c, "create item category", err)
		return
	}
	c.JSON(http.StatusCreated, categoryResponse{Category: cat, RequestID: reqID(c)})
}

// PUT /item-categories/:id  {"code", "name", "is_active"}
func (h *Handler) updateCategory(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req updateCategoryRequest
	if !bind(c, &req, "code, name and is_active are required") {
		return
	}
	cat, err := h.svc.UpdateCategory(c.Request.Context(), id, CategoryInput{Code: req.Code, Name: req.Name, IsActive: *req.IsActive})
	if err != nil {
		fail(c, "update item category", err)
		return
	}
	c.JSON(http.StatusOK, categoryResponse{Category: cat, RequestID: reqID(c)})
}

// DELETE /item-categories/:id  -> 204; 409 while items use it
func (h *Handler) deleteCategory(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := h.svc.DeleteCategory(c.Request.Context(), id); err != nil {
		fail(c, "delete item category", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ---- Items ----

// GET /items
func (h *Handler) listItems(c *gin.Context) {
	list, err := h.svc.ListItems(c.Request.Context())
	if err != nil {
		fail(c, "list items", err)
		return
	}
	c.JSON(http.StatusOK, itemsResponse{Items: list, RequestID: reqID(c)})
}

// GET /items/options
func (h *Handler) itemOptions(c *gin.Context) {
	opts, err := h.svc.ItemOptions(c.Request.Context())
	if err != nil {
		fail(c, "item options", err)
		return
	}
	c.JSON(http.StatusOK, itemOptionsResponse{ItemOptions: opts, RequestID: reqID(c)})
}

// GET /items/:id
func (h *Handler) getItem(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	it, err := h.svc.GetItem(c.Request.Context(), id)
	if err != nil {
		fail(c, "get item", err)
		return
	}
	c.JSON(http.StatusOK, itemResponse{ItemDetail: it, RequestID: reqID(c)})
}

// POST /items  -> 201 item (active)
func (h *Handler) createItem(c *gin.Context) {
	var req itemRequest
	if !bind(c, &req, "sku, name, item_type, base_unit_id and is_sellable are required; decimals must be numbers") {
		return
	}
	it, err := h.svc.CreateItem(c.Request.Context(), req.input())
	if err != nil {
		fail(c, "create item", err)
		return
	}
	c.JSON(http.StatusCreated, itemResponse{ItemDetail: it, RequestID: reqID(c)})
}

// PUT /items/:id  -> 200 item
func (h *Handler) updateItem(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req itemRequest
	const required = "sku, name, item_type, base_unit_id, is_sellable and is_active are required; decimals must be numbers"
	if !bind(c, &req, required) {
		return
	}
	if req.IsActive == nil {
		apierror.Abort(c, http.StatusBadRequest, required)
		return
	}
	it, err := h.svc.UpdateItem(c.Request.Context(), id, req.input())
	if err != nil {
		fail(c, "update item", err)
		return
	}
	c.JSON(http.StatusOK, itemResponse{ItemDetail: it, RequestID: reqID(c)})
}

// DELETE /items/:id  -> 204; 409 while recipes, stock or sales refer to it
func (h *Handler) deleteItem(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := h.svc.DeleteItem(c.Request.Context(), id); err != nil {
		fail(c, "delete item", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ---- Item suppliers ----

// GET /items/:id/suppliers
func (h *Handler) listItemSuppliers(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	list, err := h.svc.ListItemSuppliers(c.Request.Context(), id)
	if err != nil {
		fail(c, "list item suppliers", err)
		return
	}
	c.JSON(http.StatusOK, itemSuppliersResponse{Suppliers: list, RequestID: reqID(c)})
}

// POST /items/:id/suppliers  {"supplier_id", "supplier_sku"?, "is_preferred", "note"?}  -> 201 the item's suppliers
func (h *Handler) addItemSupplier(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req supplierLinkRequest
	if !bind(c, &req, "supplier_id and is_preferred are required") {
		return
	}
	actor, _ := auth.CurrentIdentity(c)
	list, err := h.svc.AddItemSupplier(c.Request.Context(), id, req.input(), actor.UserID)
	if err != nil {
		fail(c, "add item supplier", err)
		return
	}
	c.JSON(http.StatusCreated, itemSuppliersResponse{Suppliers: list, RequestID: reqID(c)})
}

// PUT /items/:id/suppliers/:linkId  {"supplier_sku"?, "is_preferred", "note"?}  -> 200 the item's suppliers
func (h *Handler) updateItemSupplier(c *gin.Context) {
	id, linkID, ok := linkPath(c)
	if !ok {
		return
	}
	var req supplierLinkRequest
	if !bind(c, &req, "is_preferred is required") {
		return
	}
	list, err := h.svc.UpdateItemSupplier(c.Request.Context(), id, linkID, req.input())
	if err != nil {
		fail(c, "update item supplier", err)
		return
	}
	c.JSON(http.StatusOK, itemSuppliersResponse{Suppliers: list, RequestID: reqID(c)})
}

// DELETE /items/:id/suppliers/:linkId  -> 204
func (h *Handler) removeItemSupplier(c *gin.Context) {
	id, linkID, ok := linkPath(c)
	if !ok {
		return
	}
	if err := h.svc.RemoveItemSupplier(c.Request.Context(), id, linkID); err != nil {
		fail(c, "remove item supplier", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// linkPath reads :id and :linkId.
func linkPath(c *gin.Context) (int64, int64, bool) {
	id, ok := pathID(c)
	if !ok {
		return 0, 0, false
	}
	linkID, err := strconv.ParseInt(c.Param("linkId"), 10, 64)
	if err != nil || linkID <= 0 {
		apierror.Abort(c, http.StatusBadRequest, "linkId must be a positive number")
		return 0, 0, false
	}
	return id, linkID, true
}

// ---- Helpers ----

func bind(c *gin.Context, req any, message string) bool {
	if err := c.ShouldBindJSON(req); err != nil {
		apierror.Abort(c, http.StatusBadRequest, message)
		return false
	}
	return true
}

func pathID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		apierror.Abort(c, http.StatusBadRequest, "id must be a positive number")
		return 0, false
	}
	return id, true
}

func reqID(c *gin.Context) string {
	return requestid.FromContext(c.Request.Context())
}

// fail maps an *Error to 400/404/409 with its message. Anything else is
// logged (with request_id) and hidden behind a generic 500.
func fail(c *gin.Context, op string, err error) {
	var e *Error
	if errors.As(err, &e) {
		status := map[Kind]int{
			KindInvalid:  http.StatusBadRequest,
			KindNotFound: http.StatusNotFound,
			KindConflict: http.StatusConflict,
		}[e.Kind]
		if status == 0 {
			status = http.StatusBadRequest
		}
		apierror.Abort(c, status, e.Message)
		return
	}
	slog.ErrorContext(c.Request.Context(), "inventory request failed", "op", op, "err", err)
	apierror.Abort(c, http.StatusInternalServerError, "internal server error")
}
