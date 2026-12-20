package httpapi

import (
	"encoding/base64"
	"time"

	"github.com/gin-gonic/gin"
	qrcode "github.com/skip2/go-qrcode"

	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/wiab-be/internal/app"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// ticketQRPixels is the size of the e-ticket QR image.
const ticketQRPixels = 320

// maxClaimBodyBytes fits two ID photos at the 5 MB cap as base64, plus the form.
const maxClaimBodyBytes = 15 << 20

func (h handlers) awards(c *gin.Context) {
	list, err := h.s.Awards.Awards(c.Request.Context(), userID(c))
	if err != nil {
		fail(c, err)
		return
	}
	now := time.Now()
	ok(c, dto.Awards{Awards: mapSlice(list, func(a *domain.Award) dto.Award { return awardDTO(a, now) })})
}

func (h handlers) claimAward(c *gin.Context) {
	var req dto.ClaimRequest
	if !bind(c, &req) {
		return
	}
	front, err1 := base64.StdEncoding.DecodeString(req.IDFront)
	back, err2 := base64.StdEncoding.DecodeString(req.IDBack)
	if err1 != nil || err2 != nil {
		fail(c, domain.Validation(domain.CodeIDImageInvalid, "the ID photo could not be read; please upload it again"))
		return
	}
	a, err := h.s.Awards.Claim(c.Request.Context(), userID(c), c.Param("id"), app.ClaimInput{
		Details: domain.ClaimDetails{Name: req.Name, Email: req.Email, Address1: req.Address1, Address2: req.Address2,
			Landmark: req.Landmark, Pincode: req.Pincode, City: req.City, State: req.State, Consent: req.Consent},
		IDFront: front, IDBack: back,
	})
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, awardDTO(a, time.Now()))
}

func (h handlers) grantAward(c *gin.Context) {
	var req dto.GrantAwardRequest
	if !bind(c, &req) {
		return
	}
	a, err := h.s.Awards.Grant(c.Request.Context(), req.Mobile, req.Kind, req.Label)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, awardDTO(a, time.Now()))
}

func awardDTO(a *domain.Award, now time.Time) dto.Award {
	spec := a.Spec()
	out := dto.Award{ID: a.ID, Kind: string(a.Kind), Title: spec.Title, Label: a.Label, Status: string(a.StatusAt(now)),
		ClaimBy: a.ClaimBy, ETicket: spec.ETicket, Delivery: spec.Delivery, ClaimedAt: a.ClaimedAt, Ticket: a.TicketCode}
	if a.Claim != nil {
		out.City, out.Holder = a.Claim.City, a.Claim.Name
	}
	if a.TicketCode != "" && spec.ETicket {
		if png, err := qrcode.Encode(a.TicketCode, qrcode.Medium, ticketQRPixels); err == nil {
			out.TicketQR = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
		}
	}
	return out
}
