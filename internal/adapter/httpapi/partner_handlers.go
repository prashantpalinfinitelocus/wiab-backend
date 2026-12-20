package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// partnerSSO answers the partner URL that signs the player in there. The web server redirects the browser to it;
// the URL carries a single-use token, so it is never cached.
func (h handlers) partnerSSO(c *gin.Context) {
	redirect, err := h.s.Partners.Login(c.Request.Context(), userID(c), domain.PartnerID(c.Param("partner")))
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	ok(c, dto.PartnerSSO{RedirectURL: redirect})
}
