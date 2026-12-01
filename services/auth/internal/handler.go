package internal

import (
	"context"
	"errors"
	"html/template"
	"mime"
	"net/http"

	authserv "chatflow/gen/auth_service/v1"
	"chatflow/services/auth"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type RegisterRequest struct {
	Name     string `json:"name"`
	Login    string `json:"login"`
	Password string `json:"password"`
	Email    string `json:"email"`
}

type LoginRequest struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

type Handler struct {
	service *Service
	authserv.UnsafeTokenServiceServer
	authserv.UnsafeUserServiceServer
}

func NewHandler(service *Service) *Handler {

	return &Handler{service: service}
}

func (h *Handler) UserByID(ctx context.Context, request *authserv.UserByIDRequest) (*authserv.UserByIDResponse, error) {

	user, err := h.service.UserByID(ctx, int(request.Id))
	if err != nil {
		if errors.Is(err, ErrUserDoesntExist) {
			return nil, status.Error(codes.NotFound, err.Error())
		}
		return nil, status.Error(codes.Internal, internalErrorText)
	}

	return &authserv.UserByIDResponse{
		Id:    int64(user.ID),
		Login: user.Login,
		Name:  user.Name,
		Email: user.Email,
	}, nil
}

func (h *Handler) UsersExcept(ctx context.Context, request *authserv.UserIDRequest) (*authserv.UsersResponse, error) {

	users, err := h.service.GetUserExcept(ctx, int(request.Id))
	if err != nil {
		return nil, err
	}

	return &authserv.UsersResponse{Users: users}, nil
}

func (h *Handler) CheckToken(ctx context.Context, token *authserv.TokenRequest) (*authserv.TokenResponse, error) {

	userID, err := h.service.CheckToken(ctx, token.Token)
	if err != nil {
		if errors.Is(err, ErrInvalidToken) {
			return nil, status.Error(codes.Unauthenticated, err.Error())
		}
		return nil, status.Error(codes.Internal, internalErrorText)
	}

	return &authserv.TokenResponse{UserID: int64(userID)}, nil
}

func (h *Handler) RegisterRouter() *gin.Engine {

	r := gin.Default()

	r.SetHTMLTemplate(template.Must(template.ParseFS(auth.Templates, "web/*.html")))

	r.GET("/register", h.Registration)
	r.GET("/login", h.Authorization)

	auth := r.Group("/auth")
	auth.Use(jsonOnly())
	{
		auth.POST("/register", h.Register)
		auth.POST("/login", h.Login)
		auth.POST("/logout", h.Logout)
	}

	return r
}

func (h *Handler) Registration(c *gin.Context) {
	c.HTML(http.StatusOK, "register.html", nil)
}

func (h *Handler) Authorization(c *gin.Context) {
	c.HTML(http.StatusOK, "login.html", nil)
}

func (h *Handler) Register(c *gin.Context) {

	var registerRequest RegisterRequest
	if err := c.ShouldBindJSON(&registerRequest); err != nil {
		c.Status(http.StatusBadRequest)
		return
	}

	request := RegisterInput{
		Name:     registerRequest.Name,
		Login:    registerRequest.Login,
		Password: registerRequest.Password,
		Email:    registerRequest.Email,
	}

	if err := h.service.RegisterUser(c.Request.Context(), request); err != nil {
		if errors.Is(err, ErrInvalidEmail) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.Status(http.StatusBadRequest)
		return
	}

	c.JSON(http.StatusCreated, gin.H{})
}

func (h *Handler) Login(c *gin.Context) {

	var request LoginRequest
	if err := c.ShouldBindJSON(&request); err != nil {

		return
	}

	_, token, err := h.service.LoginUser(c.Request.Context(),
		request.Login,
		request.Password,
	)

	if err != nil {
		return
	}

	// Устанавливает, кто может переходить на сайт по ссылкам
	c.SetSameSite(http.SameSiteLaxMode)

	// Задаем куки. Path определяет путь по которому будут работать куки. Secure определяет доступность для не https соединений
	c.SetCookie(tokenKey, token, cookieMaxAge, "/", "", true, true)

	c.JSON(http.StatusOK, gin.H{})
}

func (h *Handler) Logout(c *gin.Context) {

	if token, err := c.Cookie(tokenKey); err == nil {
		if err = h.service.Logout(c.Request.Context(), token); err != nil {
			return
		}
	}

	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(tokenKey, emptyToken, removeCookieAge, "/", "", true, true)

	c.Status(http.StatusOK)
}

func jsonOnly() gin.HandlerFunc {
	return func(c *gin.Context) {

		if c.Request.Method == http.MethodPost && c.Request.ContentLength != 0 {
			mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
			if err != nil || mediaType != jsonMediaType {
				c.AbortWithStatusJSON(http.StatusUnsupportedMediaType, gin.H{
					"error": notJSONText,
				})
				return
			}
		}

		c.Next()
	}
}
