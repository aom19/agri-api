package handlers

import (
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/gin-gonic/gin"
)

type RBACHandler struct {
	service *usecase.RBACService
	audit   *usecase.AuditService
}

func NewRBACHandler(service *usecase.RBACService, audit *usecase.AuditService) *RBACHandler {
	return &RBACHandler{service: service, audit: audit}
}

// ─── Roles ────────────────────────────────────────────────────────────────────

// Adminul creează, editează și șterge roluri (T148); regulile sunt în domain/rbac.go și RBACService.

type roleRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// own = doar lucrările lui, all = toate datele
	DataScope string `json:"data_scope"`
	// numele permisiunilor, de exemplu machines:read; cele de care depind se adaugă singure
	Permissions []string `json:"permissions"`
}

func (r roleRequest) input() domain.RoleInput {
	return domain.RoleInput{Name: r.Name, Description: r.Description, DataScope: domain.DataScope(r.DataScope), Permissions: r.Permissions}
}

func respondRoleError(c *gin.Context, err error) {
	var invalid *usecase.RoleInputError
	switch {
	case errors.As(err, &invalid):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, usecase.ErrRoleNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, usecase.ErrRoleLocked), errors.Is(err, usecase.ErrRoleSystem),
		errors.Is(err, repository.ErrRoleInUse), errors.Is(err, repository.ErrRoleHasOpenWork):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Rolul nu a putut fi salvat"})
	}
}

func (h *RBACHandler) logRole(c *gin.Context, role *domain.Role, action string, changes map[string]interface{}) {
	if h.audit == nil {
		return
	}
	changes["name"] = role.Name
	h.audit.Log("role", auditID(role.ID), action, currentActorID(c), changes)
}

// permissionNames întoarce permisiunile rolului, pentru jurnal; la eroare, nimic.
func (h *RBACHandler) permissionNames(roleID int64) []string {
	permissions, err := h.service.GetRolePermissions(roleID)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(permissions))
	for _, permission := range permissions {
		names = append(names, permission.Name)
	}
	return names
}

// missingFrom întoarce numele din names care nu sunt în list.
func missingFrom(list, names []string) []string {
	var missing []string
	for _, name := range names {
		if !slices.Contains(list, name) {
			missing = append(missing, name)
		}
	}
	return missing
}

// CreateRole creează un rol nou.
// @Summary      Rol nou
// @Tags         roles
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        payload body roleRequest true "Numele, ce date vede și permisiunile"
// @Success      201 {object} domain.Role
// @Failure      400 {object} object{error=string}
// @Router       /roles [post]
func (h *RBACHandler) CreateRole(c *gin.Context) {
	var req roleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Datele rolului nu sunt valide"})
		return
	}
	role, err := h.service.CreateRole(req.input())
	if err != nil {
		respondRoleError(c, err)
		return
	}
	h.logRole(c, role, "create", map[string]interface{}{"data_scope": role.DataScope, "permissions": h.permissionNames(role.ID)})
	c.JSON(http.StatusCreated, role)
}

// UpdateRole schimbă numele, descrierea, datele văzute și permisiunile unui rol.
// @Summary      Editare rol
// @Tags         roles
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID rol"
// @Param        payload body roleRequest true "Numele, ce date vede și permisiunile"
// @Success      200 {object} domain.Role
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Failure      409 {object} object{error=string}
// @Router       /roles/{id} [put]
func (h *RBACHandler) UpdateRole(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	var req roleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Datele rolului nu sunt valide"})
		return
	}
	before, _ := h.service.GetRoleByID(id)
	oldPermissions := h.permissionNames(id)
	role, err := h.service.UpdateRole(id, req.input())
	if err != nil {
		respondRoleError(c, err)
		return
	}
	permissions := h.permissionNames(id)
	changes := map[string]interface{}{"data_scope": role.DataScope}
	if before != nil {
		changes["old_name"], changes["old_data_scope"] = before.Name, before.DataScope
	}
	// doar diferența: listele întregi nu se pot compara cu ochiul
	if added := missingFrom(oldPermissions, permissions); len(added) > 0 {
		changes["added_permissions"] = added
	}
	if removed := missingFrom(permissions, oldPermissions); len(removed) > 0 {
		changes["removed_permissions"] = removed
	}
	h.logRole(c, role, "update", changes)
	c.JSON(http.StatusOK, role)
}

// DeleteRole șterge un rol creat din aplicație, dacă nu îl are niciun cont.
// @Summary      Ștergere rol
// @Tags         roles
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID rol"
// @Success      204
// @Failure      404 {object} object{error=string}
// @Failure      409 {object} object{error=string}
// @Router       /roles/{id} [delete]
func (h *RBACHandler) DeleteRole(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	role, err := h.service.DeleteRole(id)
	if err != nil {
		respondRoleError(c, err)
		return
	}
	h.logRole(c, role, "delete", map[string]interface{}{})
	c.Status(http.StatusNoContent)
}

type assignRoleRequest struct {
	RoleID int64 `json:"role_id" binding:"required"`
}

func (h *RBACHandler) GetAllRoles(c *gin.Context) {
	roles, err := h.service.GetAllRoles()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, roles)
}

func (h *RBACHandler) GetRole(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	role, err := h.service.GetRoleByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, role)
}

// ─── Permissions pe rol ───────────────────────────────────────────────────────

func (h *RBACHandler) GetRolePermissions(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	perms, err := h.service.GetRolePermissions(id)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, perms)
}

// ─── Permissions list ─────────────────────────────────────────────────────────

func (h *RBACHandler) GetAllPermissions(c *gin.Context) {
	perms, err := h.service.GetAllPermissions()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, perms)
}

func (h *RBACHandler) GetPermission(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}

	perm, err := h.service.GetPermissionByID(id)
	if err != nil {
		if err.Error() == "permission not found" {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, perm)
}

// ─── My permissions ─────────────────────────────────────────────────────────

// GetMyPermissions returnează permisiunile rolului utilizatorului autentificat.
// Nu necesită nicio permisiune specială — doar un token valid.
func (h *RBACHandler) GetMyPermissions(c *gin.Context) {
	roleIDRaw, exists := c.Get("role_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing role in context"})
		return
	}
	roleIDFloat, ok := roleIDRaw.(float64)
	if !ok || roleIDFloat <= 0 {
		c.JSON(http.StatusForbidden, gin.H{"error": "invalid role in token"})
		return
	}
	perms, err := h.service.GetRolePermissions(int64(roleIDFloat))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, perms)
}

// ─── Assign role to user ──────────────────────────────────────────────────────

func (h *RBACHandler) AssignRoleToUser(c *gin.Context) {
	userID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}
	var req assignRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := h.service.AssignRoleToUser(userID, req.RoleID); err != nil {
		c.JSON(userErrorStatus(err), gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "role assigned, user sessions revoked"})
}
