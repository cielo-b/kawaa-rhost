package identity

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/httpx"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func meta(c *gin.Context) Meta {
	return Meta{RequestID: httpx.RequestID(c), IP: c.ClientIP(), UserAgent: c.Request.UserAgent()}
}

// RegisterPublic registers routes that need no access token.
func (h *Handler) RegisterPublic(r gin.IRoutes, limit gin.HandlerFunc) {
	r.POST("/auth/login", limit, httpx.Handle(h.login))
	// Not limited: it takes a token nobody can guess, checks no password, and every signed-in phone needs it.
	r.POST("/auth/refresh", httpx.Handle(h.refresh))
	r.GET("/app/security", httpx.Handle(h.publicSecurity))
	r.POST("/auth/2fa/verify", limit, httpx.Handle(h.verifyTwoFactor))
	r.POST("/auth/2fa/enroll/setup", limit, httpx.Handle(h.enrollSetup))
	r.POST("/auth/2fa/enroll/enable", limit, httpx.Handle(h.enrollEnable))
}

// RegisterAuthenticated registers routes that need a token but no active organization.
func (h *Handler) RegisterAuthenticated(r gin.IRoutes) {
	r.POST("/auth/logout", httpx.Handle(h.logout))
	r.POST("/auth/password", httpx.Handle(h.changePassword))
	r.GET("/auth/2fa", httpx.Handle(h.twoFactorStatus))
	r.POST("/auth/2fa/setup", httpx.Handle(h.setupTwoFactor))
	r.POST("/auth/2fa/enable", httpx.Handle(h.enableTwoFactor))
	r.POST("/auth/2fa/disable", httpx.Handle(h.disableTwoFactor))
	r.POST("/auth/switch-organization", httpx.Handle(h.switchOrg))
	r.GET("/me", httpx.Handle(h.me))

	// Either admin tier may read who belongs to an organization. Read-only:
	// members are added and changed by the organization itself.
	r.GET("/organizations/:id/members", authz.RequireAdminTier(), httpx.Handle(h.listOrganizationMembers))

	// Appointing an organization's administrator: the one write the tier above
	// an organization can make inside it, because an organization that has lost
	// its last administrator cannot appoint another itself.
	r.POST("/organizations/:id/administrators", authz.RequireAdminTier(), httpx.Handle(h.appointOrganizationAdmin))

	// Appointing administrators above the organization is the system tier's alone.
	r.GET("/admins", authz.RequireSystemAdmin(), httpx.Handle(h.listAdmins))
	r.POST("/admins", authz.RequireSystemAdmin(), httpx.Handle(h.createAdmin))
	r.PATCH("/admins/:id", authz.RequireSystemAdmin(), httpx.Handle(h.updateAdmin))
	// Any administrator may read the platform's session rules; only the system tier sets them.
	r.GET("/platform/security-settings", authz.RequireAdminTier(), httpx.Handle(h.securitySettings))
	r.PUT("/platform/security-settings", authz.RequireSystemAdmin(), httpx.Handle(h.setSecuritySettings))
	r.POST("/admins/:id/2fa/reset", authz.RequireSystemAdmin(), httpx.Handle(h.resetAdminTwoFactor))
}

func (h *Handler) listOrganizationMembers(c *gin.Context) error {
	orgID, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	page, err := httpx.ParsePage(c)
	if err != nil {
		return err
	}
	res, err := h.svc.ListOrganizationMembers(c.Request.Context(), authz.From(c), orgID, page)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) updateMember(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in UpdateMemberInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	member, err := h.svc.SetMemberStatus(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, member)
	return nil
}

func (h *Handler) createRole(c *gin.Context) error {
	var in CreateRoleInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	role, err := h.svc.CreateRole(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, role)
	return nil
}

func (h *Handler) updateRole(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in UpdateRoleInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	role, err := h.svc.UpdateRole(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, role)
	return nil
}

func (h *Handler) deleteRole(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteRole(c.Request.Context(), authz.From(c), id, meta(c)); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func (h *Handler) editMember(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in EditMemberInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	member, err := h.svc.EditMember(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, member)
	return nil
}

func (h *Handler) setMemberRoles(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in SetMemberRolesInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	member, err := h.svc.SetMemberRoles(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, member)
	return nil
}

func (h *Handler) memberPermissions(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	items, err := h.svc.MemberPermissionOverrides(c.Request.Context(), authz.From(c), id)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, items)
	return nil
}

func (h *Handler) setMemberPermissions(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in SetPermissionOverridesInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	items, err := h.svc.SetMemberPermissionOverrides(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, items)
	return nil
}

func (h *Handler) appointOrganizationAdmin(c *gin.Context) error {
	orgID, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in AppointAdminInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	member, err := h.svc.AppointOrganizationAdmin(c.Request.Context(), authz.From(c), orgID, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, member)
	return nil
}

func (h *Handler) listAdmins(c *gin.Context) error {
	admins, err := h.svc.ListAdmins(c.Request.Context(), c.Query("level"), c.Query("country_code"))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": admins})
	return nil
}

func (h *Handler) createAdmin(c *gin.Context) error {
	var in CreateAdminInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	admin, err := h.svc.CreateAdmin(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, admin)
	return nil
}

func (h *Handler) updateAdmin(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in UpdateAdminInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	admin, err := h.svc.SetAdminStatus(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, admin)
	return nil
}

// RegisterTenant registers routes that run inside the active organization.
func (h *Handler) RegisterTenant(r gin.IRoutes) {
	// member.read and member.manage may be held for some sites only; the service holds such a caller
	// to the people who work there (memberscope.go). Permission exceptions and roles themselves are the
	// whole organization's.
	r.GET("/members", authz.RequirePermission("member.read"), httpx.Handle(h.listMembers))
	r.POST("/members", authz.RequirePermission("member.manage"), httpx.Handle(h.addMember))
	r.PATCH("/members/:id", authz.RequirePermission("member.manage"), httpx.Handle(h.updateMember))
	r.PATCH("/members/:id/details", authz.RequirePermission("member.manage"), httpx.Handle(h.editMember))
	r.PUT("/members/:id/roles", authz.RequirePermission("member.manage"), httpx.Handle(h.setMemberRoles))
	r.GET("/members/:id/permissions", authz.RequirePermission("member.read"), httpx.Handle(h.memberPermissions))
	r.PUT("/members/:id/permissions", authz.RequireOrgWide("member.manage"), httpx.Handle(h.setMemberPermissions))
	r.PUT("/members/:id/2fa/require", authz.RequirePermission("member.manage"), httpx.Handle(h.requireMemberTwoFactor))
	r.POST("/members/:id/2fa/reset", authz.RequirePermission("member.manage"), httpx.Handle(h.resetMemberTwoFactor))
	r.POST("/members/:id/unlock", authz.RequirePermission("member.manage"), httpx.Handle(h.unlockMember))
	r.POST("/members/:id/password", authz.RequirePermission("member.manage"), httpx.Handle(h.resetMemberPassword))
	r.GET("/roles", authz.RequirePermission("role.read"), httpx.Handle(h.listRoles))
	r.POST("/roles", authz.RequireOrgWide("role.manage"), httpx.Handle(h.createRole))
	r.PATCH("/roles/:id", authz.RequireOrgWide("role.manage"), httpx.Handle(h.updateRole))
	r.DELETE("/roles/:id", authz.RequireOrgWide("role.manage"), httpx.Handle(h.deleteRole))
	r.GET("/permissions", httpx.Handle(h.listPermissions))
}

func (h *Handler) login(c *gin.Context) error {
	var in LoginInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, challenge, err := h.svc.Login(c.Request.Context(), in, meta(c))
	if err != nil {
		return err
	}
	if challenge != nil {
		c.JSON(http.StatusOK, challenge)
		return nil
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) refresh(c *gin.Context) error {
	var in RefreshInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.Refresh(c.Request.Context(), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) logout(c *gin.Context) error {
	if err := h.svc.Logout(c.Request.Context(), authz.From(c), meta(c)); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func (h *Handler) switchOrg(c *gin.Context) error {
	var in SwitchInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.SwitchOrganization(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) me(c *gin.Context) error {
	res, err := h.svc.Me(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) listMembers(c *gin.Context) error {
	page, err := httpx.ParsePage(c)
	if err != nil {
		return err
	}
	res, err := h.svc.ListMembers(c.Request.Context(), authz.From(c), page)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) addMember(c *gin.Context) error {
	var in AddMemberInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.AddMember(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, res)
	return nil
}

func (h *Handler) listRoles(c *gin.Context) error {
	res, err := h.svc.ListRoles(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) listPermissions(c *gin.Context) error {
	res, err := h.svc.ListPermissions(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) verifyTwoFactor(c *gin.Context) error {
	var in VerifyTwoFactorInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.VerifyTwoFactor(c.Request.Context(), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) twoFactorStatus(c *gin.Context) error {
	res, err := h.svc.TwoFactorStatus(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) setupTwoFactor(c *gin.Context) error {
	var in SetupTwoFactorInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.SetupTwoFactor(c.Request.Context(), authz.From(c), in)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) enableTwoFactor(c *gin.Context) error {
	var in EnableTwoFactorInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.EnableTwoFactor(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) disableTwoFactor(c *gin.Context) error {
	var in DisableTwoFactorInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	if err := h.svc.DisableTwoFactor(c.Request.Context(), authz.From(c), in, meta(c)); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func (h *Handler) resetMemberTwoFactor(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.ResetMemberTwoFactor(c.Request.Context(), authz.From(c), id, meta(c)); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func (h *Handler) resetAdminTwoFactor(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.ResetAdminTwoFactor(c.Request.Context(), authz.From(c), id, meta(c)); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func (h *Handler) enrollSetup(c *gin.Context) error {
	var in EnrollSetupInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.EnrollSetup(c.Request.Context(), in)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) enrollEnable(c *gin.Context) error {
	var in EnrollEnableInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.EnrollEnable(c.Request.Context(), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) requireMemberTwoFactor(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in RequireTwoFactorInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	member, err := h.svc.RequireMemberTwoFactor(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, member)
	return nil
}

func (h *Handler) changePassword(c *gin.Context) error {
	var in ChangePasswordInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	if err := h.svc.ChangePassword(c.Request.Context(), authz.From(c), in, meta(c)); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

// publicSecurity tells the dashboard how long it may sit idle, and the phone app whether its sign-in
// screen may set the server address, before anybody has signed in. The lockout numbers are not given
// away.
func (h *Handler) publicSecurity(c *gin.Context) error {
	v, err := h.svc.SecuritySettings(c.Request.Context())
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"idle_timeout_minutes": v.IdleTimeoutMinutes, "app_server_choice": v.AppServerChoice})
	return nil
}

func (h *Handler) securitySettings(c *gin.Context) error {
	v, err := h.svc.SecuritySettings(c.Request.Context())
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, v)
	return nil
}

func (h *Handler) setSecuritySettings(c *gin.Context) error {
	var in SecuritySettings
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	v, err := h.svc.SetSecuritySettings(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, v)
	return nil
}
