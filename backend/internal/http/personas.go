package http

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"legos-factory/backend/internal/usecase"
)

func (s *Server) personasUnavailable(c echo.Context) error {
	return errorJSON(c, http.StatusServiceUnavailable, "PERSONAS_UNAVAILABLE", "agents are not configured")
}

func (s *Server) handleListPersonas(c echo.Context) error {
	if s.Personas == nil {
		return s.personasUnavailable(c)
	}
	ps, err := s.Personas.List(c.Request().Context(), currentUser(c))
	if err != nil {
		return mapDomainError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"personas": ps})
}

func (s *Server) handlePersonaTemplates(c echo.Context) error {
	return c.JSON(http.StatusOK, usecase.PersonaTemplates())
}

func (s *Server) handleListHarnesses(c echo.Context) error {
	if s.Personas == nil || s.Personas.Agents == nil {
		return s.personasUnavailable(c)
	}
	hs, err := s.Personas.Harnesses(c.Request().Context(), currentUser(c))
	if err != nil {
		return mapDomainError(c, err)
	}
	return c.JSON(http.StatusOK, hs)
}

func (s *Server) handleCreatePersona(c echo.Context) error {
	if s.Personas == nil {
		return s.personasUnavailable(c)
	}
	var in usecase.PersonaInput
	if err := c.Bind(&in); err != nil {
		return errorJSON(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body")
	}
	p, err := s.Personas.Create(c.Request().Context(), currentUser(c), in)
	if err != nil {
		return mapDomainError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"persona": p})
}

func (s *Server) handleGetPersona(c echo.Context) error {
	if s.Personas == nil {
		return s.personasUnavailable(c)
	}
	p, err := s.Personas.Get(c.Request().Context(), currentUser(c), c.Param("id"))
	if err != nil {
		return mapDomainError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"persona": p})
}

func (s *Server) handleUpdatePersona(c echo.Context) error {
	if s.Personas == nil {
		return s.personasUnavailable(c)
	}
	var in usecase.PersonaPatch
	if err := c.Bind(&in); err != nil {
		return errorJSON(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body")
	}
	p, err := s.Personas.Update(c.Request().Context(), currentUser(c), c.Param("id"), in)
	if err != nil {
		return mapDomainError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"persona": p})
}

func (s *Server) handleDeletePersona(c echo.Context) error {
	if s.Personas == nil {
		return s.personasUnavailable(c)
	}
	if err := s.Personas.Delete(c.Request().Context(), currentUser(c), c.Param("id")); err != nil {
		return mapDomainError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}
