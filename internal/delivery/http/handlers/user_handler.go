package handlers

import (
	"agri-api/internal/repository"
	"agri-api/internal/usecase"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

type UserHandler struct {
	service *usecase.UserService
	audit   *usecase.AuditService
	notif   *usecase.NotificationService
}

func NewUserHandler(service *usecase.UserService, opts ...func(*UserHandler)) *UserHandler {
	h := &UserHandler{service: service}
	for _, o := range opts {
		o(h)
	}
	return h
}

func WithUserAudit(a *usecase.AuditService) func(*UserHandler) {
	return func(h *UserHandler) { h.audit = a }
}

func WithUserNotif(n *usecase.NotificationService) func(*UserHandler) {
	return func(h *UserHandler) { h.notif = n }
}

func (h *UserHandler) userNotificationMessage(id int64) string {
	message, err := h.service.GetUserDisplayName(id)
	if err != nil || message == "" {
		return "utilizator"
	}
	return message
}

type createUserRequest struct {
	Email          string `json:"email" binding:"required,email"`
	Password       string `json:"password" binding:"omitempty,min=8"`
	RoleID         int64  `json:"role_id" binding:"required"`
	EmailConfirmed bool   `json:"email_confirmed"`
}

type updateUserRequest struct {
	Email          string `json:"email" binding:"required,email"`
	Password       string `json:"password" binding:"omitempty,min=8"`
	RoleID         int64  `json:"role_id" binding:"required"`
	EmailConfirmed bool   `json:"email_confirmed"`
}

// GetAll listează conturile.
// @Summary      Listare utilizatori
// @Tags         users
// @Produce      json
// @Security     BearerAuth
// @Param        q query string false "E-mail sau rol"
// @Param        page query int false "Pagina (de la 1); fără ea, lista întreagă ca tablou"
// @Param        page_size query int false "Rânduri pe pagină (implicit 25, maxim 200)"
// @Success      200 {object} object{items=[]domain.User,total=int,page=int,page_size=int} "Cu page: pagina; fără page: tabloul domain.User"
// @Failure      400 {object} object{error=string}
// @Router       /users [get]
func (h *UserHandler) GetAll(c *gin.Context) {
	filter, page, ok := listRequest(c)
	if !ok {
		return
	}
	users, total, err := h.service.ListUsers(filter, page)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	respondList(c, users, total, page)
}

func (h *UserHandler) GetByID(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}

	user, err := h.service.GetUserByID(id)
	if err != nil {
		if err.Error() == "user not found" {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, user)
}

func (h *UserHandler) Create(c *gin.Context) {
	var req createUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"errors": validationErrors(err)})
		return
	}

	user, err := h.service.CreateUser(req.Email, req.Password, req.RoleID, req.EmailConfirmed)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, user)
	auditAndNotify(c, h.audit, h.notif, "user", auditID(user.ID), "create", "Utilizator creat", user.Email, map[string]interface{}{
		"email":           user.Email,
		"role_id":         user.RoleID,
		"email_confirmed": user.EmailConfirmed,
	})
}

func (h *UserHandler) Update(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}

	var req updateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"errors": validationErrors(err)})
		return
	}

	user, err := h.service.UpdateUser(id, req.Email, req.RoleID, req.EmailConfirmed, req.Password)
	if err != nil {
		if err.Error() == "user not found" {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(userErrorStatus(err), gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, user)
	auditAndNotify(c, h.audit, h.notif, "user", auditID(user.ID), "update", "Utilizator actualizat", user.Email, map[string]interface{}{
		"email":           user.Email,
		"role_id":         user.RoleID,
		"email_confirmed": user.EmailConfirmed,
	})
}

func (h *UserHandler) Delete(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}

	message := h.userNotificationMessage(id)
	if err := h.service.DeleteUser(id); err != nil {
		if err.Error() == "user not found" {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(userErrorStatus(err), gin.H{"error": err.Error()})
		return
	}

	c.Status(http.StatusNoContent)
	auditAndNotify(c, h.audit, h.notif, "user", auditID(id), "delete", "Utilizator dezactivat", message, nil)
}

func (h *UserHandler) Disable(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}

	message := h.userNotificationMessage(id)
	actorID, _ := currentUserID(c)
	if err := h.service.DisableUsers(id, actorID); err != nil {
		if err.Error() == "user not found" {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(userErrorStatus(err), gin.H{"error": err.Error()})
		return
	}

	c.Status(http.StatusNoContent)
	auditAndNotify(c, h.audit, h.notif, "user", auditID(id), "disable", "Utilizator dezactivat", message, statusChange("active", "inactive"))
}

func (h *UserHandler) Enable(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}

	if err := h.service.EnableUsers(id); err != nil {
		if err.Error() == "user not found" {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.Status(http.StatusNoContent)
	message := h.userNotificationMessage(id)
	auditAndNotify(c, h.audit, h.notif, "user", auditID(id), "enable", "Utilizator activat", message, statusChange("inactive", "active"))
}

// userErrorStatus: 409 când modificarea ar lăsa aplicația fără administrator sau e pe contul propriu.
func userErrorStatus(err error) int {
	if errors.Is(err, repository.ErrLastAdmin) || errors.Is(err, usecase.ErrDisableOwnAccount) {
		return http.StatusConflict
	}
	return http.StatusBadRequest
}
