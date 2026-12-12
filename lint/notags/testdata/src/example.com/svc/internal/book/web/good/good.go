package good

type AddRequest struct {
	Address string `json:"address"`
	Label   string `json:"label,omitempty"`
}
