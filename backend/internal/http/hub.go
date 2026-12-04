package http

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"

	"legos-factory/backend/internal/hub"
)

const maxHubBody = 1 << 20

// handleHubMCP is MCP Streamable HTTP with plain JSON replies; the bearer hub token, not the user session, is the only credential.
func (s *Server) handleHubMCP(c echo.Context) error {
	if s.Hub == nil {
		return errorJSON(c, http.StatusServiceUnavailable, "UNAVAILABLE", "the MCP hub is not configured")
	}
	token, ok := strings.CutPrefix(c.Request().Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		return errorJSON(c, http.StatusUnauthorized, "UNAUTHENTICATED", "hub token required")
	}
	sess, err := s.Hub.Sessions.Resolve(c.Request().Context(), token)
	if errors.Is(err, hub.ErrUnknownSession) {
		return errorJSON(c, http.StatusUnauthorized, "UNAUTHENTICATED", "unknown or expired hub token")
	}
	if err != nil {
		return errorJSON(c, http.StatusInternalServerError, "INTERNAL", "could not check the hub token")
	}
	body, err := io.ReadAll(io.LimitReader(c.Request().Body, maxHubBody+1))
	if err != nil || len(body) > maxHubBody {
		return errorJSON(c, http.StatusRequestEntityTooLarge, "TOO_LARGE", "request body is over 1 MiB")
	}
	out, err := s.Hub.Handle(c.Request().Context(), sess, body)
	if err != nil {
		return errorJSON(c, http.StatusInternalServerError, "INTERNAL", "the hub could not answer")
	}
	if out == nil {
		return c.NoContent(http.StatusAccepted)
	}
	return c.JSONBlob(http.StatusOK, out)
}
