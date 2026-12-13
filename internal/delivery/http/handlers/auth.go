package handlers

import (
	"agri-api/internal/usecase"
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// ErrCodeAccountDisabled e codul din răspuns când contul a fost dezactivat: interfața arată motivul
// în loc de „Sesiunea a expirat” (T112).
const ErrCodeAccountDisabled = "account_disabled"

func accountDisabledBody() gin.H {
	return gin.H{"error": "Contul tău a fost dezactivat. Contactează administratorul.", "code": ErrCodeAccountDisabled}
}

type AuthHandler struct {
	authService *usecase.AuthService
}

func NewAuthHandler(authService *usecase.AuthService) *AuthHandler {
	return &AuthHandler{authService: authService}
}

// Login autentifică un utilizator
// @Summary      Login
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        body body object{email=string,phone=string,password=string} true "Credențiale: e-mail sau telefon (T68)"
// @Success      200 {object} object{access_token=string,refresh_token=string,must_change_password=bool}
// @Failure      400 {object} object{errors=object}
// @Failure      401 {object} object{error=string}
// @Failure      403 {object} object{error=string,code=string} "Cont neconfirmat sau dezactivat (code=account_disabled)"
// @Failure      429 {object} object{error=string,retry_after=int} "Prea multe parole greșite; retry_after e în secunde (T139)"
// @Router       /auth/login [post]
func (h *AuthHandler) Login(c *gin.Context) {
	var req struct {
		Email    string `json:"email" binding:"required_without=Phone,omitempty,email"`
		Phone    string `json:"phone" binding:"required_without=Email"`
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"errors": validationErrors(err)})
		return
	}

	var (
		result *usecase.LoginResult
		err    error
	)
	if req.Email != "" {
		result, err = h.authService.LoginWithResult(req.Email, req.Password)
	} else {
		result, err = h.authService.LoginByPhone(req.Phone, req.Password)
	}
	if err != nil {
		var tooMany *usecase.TooManyLoginAttemptsError
		if errors.As(err, &tooMany) {
			seconds := int(math.Ceil(tooMany.Wait.Seconds()))
			c.Header("Retry-After", strconv.Itoa(seconds))
			c.JSON(http.StatusTooManyRequests, gin.H{"error": tooMany.Error(), "retry_after": seconds})
			return
		}
		if errors.Is(err, usecase.ErrEmailNotConfirmed) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Contul nu este confirmat. Verifică emailul pentru link-ul de activare."})
			return
		}
		if errors.Is(err, usecase.ErrAccountDisabled) {
			c.JSON(http.StatusForbidden, accountDisabledBody())
			return
		}
		if req.Email == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Telefon sau parolă incorectă"})
			return
		}
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Email sau parolă incorectă"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"access_token":         result.AccessToken,
		"refresh_token":        result.RefreshToken,
		"must_change_password": result.MustChangePassword,
	})

}

// Refresh rotează refresh token-ul și emite un access token nou
// @Summary      Refresh token
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        Authorization header string false "Bearer <access_token_vechi>"
// @Param        body body object{refresh_token=string} true "Refresh token"
// @Success      200 {object} object{access_token=string,refresh_token=string}
// @Failure      400 {object} object{errors=object}
// @Failure      401 {object} object{error=string,code=string} "Sesiune invalidă sau cont dezactivat (code=account_disabled)"
// @Router       /auth/refresh [post]
func (h *AuthHandler) Refresh(c *gin.Context) {
	var req struct {
		RefreshToken string `json:"refresh_token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"errors": validationErrors(err)})
		return
	}

	// Extrage access token-ul vechi din header pentru blacklisting
	oldAccessToken := ""
	if authHeader := c.GetHeader("Authorization"); len(authHeader) > 7 {
		oldAccessToken = authHeader[7:]
	}

	newAccess, newRefresh, err := h.authService.Refresh(req.RefreshToken, oldAccessToken)
	if errors.Is(err, usecase.ErrAccountDisabled) {
		c.JSON(http.StatusUnauthorized, accountDisabledBody())
		return
	}
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Token de refresh invalid sau expirat"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"access_token": newAccess, "refresh_token": newRefresh})
}

// Logout revocă sesiunea curentă
// @Summary      Logout
// @Tags         auth
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body object{refresh_token=string} true "Refresh token"
// @Success      200 {object} object{message=string}
// @Failure      400 {object} object{errors=object}
// @Failure      500 {object} object{error=string}
// @Router       /logout [post]
func (h *AuthHandler) Logout(c *gin.Context) {
	var req struct {
		RefreshToken string `json:"refresh_token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"errors": validationErrors(err)})
		return
	}

	// Extrage access token-ul din header pentru blacklisting
	accessToken := ""
	if authHeader := c.GetHeader("Authorization"); len(authHeader) > 7 {
		accessToken = authHeader[7:]
	}

	if err := h.authService.Logout(req.RefreshToken, accessToken); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Nu s-a putut efectua deconectarea"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Deconectat cu succes"})
}

// Register înregistrează un utilizator nou
// @Summary      Register
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        body body object{email=string,password=string} true "Date utilizator"
// @Success      201 {object} object{message=string}
// @Failure      400 {object} object{error=string}
// @Router       /auth/register [post]
func (h *AuthHandler) Register(c *gin.Context) {
	var req struct {
		Email    string `json:"email" binding:"required,email"`
		Password string `json:"password" binding:"required,min=8"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"errors": validationErrors(err)})
		return
	}

	err := h.authService.Register(req.Email, req.Password)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Înregistrare eșuată: " + err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"message": "Cont creat. Verifică emailul pentru a confirma contul."})
}

// ForgotPassword inițiază resetarea parolei
// @Summary      Forgot password
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        body body object{email=string} true "Email utilizator"
// @Success      200 {object} object{message=string}
// @Failure      400 {object} object{errors=object}
// @Router       /auth/forgot-password [post]
func (h *AuthHandler) ForgotPassword(c *gin.Context) {
	var req struct {
		Email string `json:"email" binding:"required,email"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"errors": validationErrors(err)})
		return
	}

	err := h.authService.ForgotPassword(req.Email)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Nu s-a putut procesa cererea"})
		return
	}
	// Răspuns generic indiferent dacă email-ul există (securitate)
	c.JSON(http.StatusOK, gin.H{"message": "Dacă adresa există în sistem, vei primi un email cu instrucțiuni de resetare"})
}

// ResetPassword resetează parola cu token-ul primit
// @Summary      Reset password
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        token path string true "Token de resetare"
// @Param        body body object{password=string,confirm_password=string} true "Parola nouă"
// @Success      200 {object} object{message=string}
// @Failure      400 {object} object{error=string}
// @Router       /auth/reset-password/{token} [post]
func (h *AuthHandler) ResetPassword(c *gin.Context) {
	token := c.Param("token")
	if token == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Token-ul de resetare este obligatoriu"})
		return
	}

	var req struct {
		Password        string `json:"password" binding:"required,min=8"`
		ConfirmPassword string `json:"confirm_password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"errors": validationErrors(err)})
		return
	}

	if req.Password != req.ConfirmPassword {
		c.JSON(http.StatusBadRequest, gin.H{"errors": gin.H{"confirm_password": "Parolele nu coincid"}})
		return
	}

	if err := h.authService.ResetPassword(token, req.Password); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Linkul de resetare este invalid sau a expirat"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Parola a fost schimbată cu succes"})
}

// ChangePassword schimbă parola utilizatorului autentificat
// @Summary      Change password
// @Tags         auth
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body object{old_password=string,new_password=string,confirm_password=string} true "Parolă"
// @Success      200 {object} object{message=string}
// @Failure      400 {object} object{error=string}
// @Failure      401 {object} object{error=string}
// @Router       /auth/change-password [post]
func (h *AuthHandler) ChangePassword(c *gin.Context) {
	userIDRaw, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "neautorizat"})
		return
	}
	userIDStr, ok := userIDRaw.(string)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "neautorizat"})
		return
	}
	userID, err := strconv.ParseInt(userIDStr, 10, 64)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "neautorizat"})
		return
	}

	var req struct {
		OldPassword     string `json:"old_password" binding:"required"`
		NewPassword     string `json:"new_password" binding:"required,min=8"`
		ConfirmPassword string `json:"confirm_password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"errors": validationErrors(err)})
		return
	}
	if req.NewPassword != req.ConfirmPassword {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Parolele noi nu coincid"})
		return
	}

	result, err := h.authService.ChangePasswordWithSession(userID, req.OldPassword, req.NewPassword)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	// celelalte sesiuni sunt revocate; clientul continuă cu perechea nouă de token-uri
	c.JSON(http.StatusOK, gin.H{
		"message":       "Parola a fost modificată cu succes",
		"access_token":  result.AccessToken,
		"refresh_token": result.RefreshToken,
	})
}

// ConfirmEmail confirmă contul folosind token-ul primit pe email.
// @Summary      Confirm email
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        body body object{token=string} true "Token confirmare"
// @Success      200 {object} object{message=string}
// @Failure      400 {object} object{error=string}
// @Router       /auth/confirm-email [post]
func (h *AuthHandler) ConfirmEmail(c *gin.Context) {
	var req struct {
		Token string `json:"token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"errors": validationErrors(err)})
		return
	}

	if err := h.authService.ConfirmEmail(req.Token); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Linkul de confirmare este invalid sau a expirat"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"status": "success", "message": "Contul tău a fost activat cu succes. Te poți autentifica."})
}

// ResendConfirmation retrimite emailul de confirmare cont.
// @Summary      Resend confirmation email
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        body body object{email=string} true "Email utilizator"
// @Success      200 {object} object{message=string}
// @Failure      400 {object} object{errors=object}
// @Router       /auth/resend-confirmation [post]
func (h *AuthHandler) ResendConfirmation(c *gin.Context) {
	var req struct {
		Email string `json:"email" binding:"required,email"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"errors": validationErrors(err)})
		return
	}

	// Răspuns generic indiferent dacă emailul există sau contul e deja confirmat
	_ = h.authService.ResendConfirmation(req.Email)
	c.JSON(http.StatusOK, gin.H{"message": "Dacă adresa există și contul nu este confirmat, vei primi un nou email de activare."})
}
