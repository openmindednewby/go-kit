package good

type Row struct{ Address string }

type Dto struct{ Address string }

func ToDto(r Row) Dto { return Dto{Address: r.Address} }
