package bad

type AddRequest struct {
	Address string `json:"address" validate:"required"` // want `notags: validation tag validate on field Address`
	Label   string `binding:"required"`                 // want `notags: validation tag binding on field Label`
}
