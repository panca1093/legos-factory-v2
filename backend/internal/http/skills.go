package http

import (
	"net/http"

	"github.com/labstack/echo/v4"
)

func (s *Server) skillsReady(c echo.Context) bool {
	if s.Skills == nil {
		_ = errorJSON(c, http.StatusServiceUnavailable, "UNAVAILABLE", "skills are not configured")
		return false
	}
	return true
}

func (s *Server) handleListSkills(c echo.Context) error {
	if !s.skillsReady(c) {
		return nil
	}
	list, err := s.Skills.List(c.Request().Context(), currentUser(c))
	if err != nil {
		return mapDomainError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"skills": list})
}

func (s *Server) skillAction(c echo.Context, act func(id string) error) error {
	if !s.skillsReady(c) {
		return nil
	}
	if err := act(c.Param("id")); err != nil {
		return mapDomainError(c, err)
	}
	v, err := s.Skills.Get(c.Request().Context(), currentUser(c), c.Param("id"))
	if err != nil {
		return mapDomainError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"skill": v})
}

func (s *Server) handleInstallSkill(c echo.Context) error {
	var req struct {
		Revision string `json:"revision"`
	}
	if err := c.Bind(&req); err != nil {
		return errorJSON(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body")
	}
	return s.skillAction(c, func(id string) error { return s.Skills.Install(c.Request().Context(), id, req.Revision) })
}

func (s *Server) handleUninstallSkill(c echo.Context) error {
	if !s.skillsReady(c) {
		return nil
	}
	id := c.Param("id")
	if err := s.Skills.Uninstall(c.Request().Context(), id); err != nil {
		return mapDomainError(c, err)
	}
	v, err := s.Skills.Get(c.Request().Context(), currentUser(c), id)
	if err != nil {
		return c.JSON(http.StatusOK, map[string]any{"skill": nil})
	}
	return c.JSON(http.StatusOK, map[string]any{"skill": v})
}

func (s *Server) handleListSkillSources(c echo.Context) error {
	if !s.skillsReady(c) {
		return nil
	}
	list, err := s.Skills.Sources(c.Request().Context())
	if err != nil {
		return mapDomainError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"sources": list})
}

func (s *Server) handleAddSkillSource(c echo.Context) error {
	if !s.skillsReady(c) {
		return nil
	}
	var req struct{ Kind, Ref string }
	if err := c.Bind(&req); err != nil {
		return errorJSON(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body")
	}
	res, err := s.Skills.AddSource(c.Request().Context(), currentUser(c), req.Kind, req.Ref)
	if err != nil {
		return mapDomainError(c, err)
	}
	return c.JSON(http.StatusCreated, res)
}

func (s *Server) handleSyncSkillSource(c echo.Context) error {
	if !s.skillsReady(c) {
		return nil
	}
	res, err := s.Skills.Sync(c.Request().Context(), currentUser(c), c.Param("id"))
	if err != nil {
		return mapDomainError(c, err)
	}
	return c.JSON(http.StatusOK, res)
}

func (s *Server) handleDeleteSkillSource(c echo.Context) error {
	if !s.skillsReady(c) {
		return nil
	}
	if err := s.Skills.DeleteSource(c.Request().Context(), c.Param("id")); err != nil {
		return mapDomainError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (s *Server) handleInstallSkillPlugin(c echo.Context) error {
	if !s.skillsReady(c) {
		return nil
	}
	var req struct {
		Revisions map[string]string `json:"revisions"`
	}
	if err := c.Bind(&req); err != nil {
		return errorJSON(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body")
	}
	res, err := s.Skills.InstallPlugin(c.Request().Context(), currentUser(c), c.Param("id"), c.Param("plugin"), req.Revisions)
	if err != nil {
		return mapDomainError(c, err)
	}
	return c.JSON(http.StatusOK, res)
}
