package types

type Invoice struct {
	OBUID         int     `json:"obuID"`
	TotalDistance float64 `json:"totalDistance"`
	TotalAmount   float64 `json:"totalAmount"`
}

type Distance struct {
	Value     float64  `json:"value"`
	OBUID     int      `json:"obuID"`
	Unix      int      `json:"unix"`
	EventID   string   `json:"eventID,omitempty"`
	Latitude  *float64 `json:"latitude,omitempty"`
	Longitude *float64 `json:"longitude,omitempty"`
}

type OBUData struct {
	OBUID     int     `json:"obuID"`
	Lat       float64 `json:"lat"`
	Long      float64 `json:"long"`
	RequestID int     `json:"requestID"`
}

type Position struct {
	Latitude  float64
	Longitude float64
	EventID   string
}
