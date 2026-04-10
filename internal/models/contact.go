package models

// Contact represents a person involved in book lending.
type Contact struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Email     string   `json:"email,omitempty"`
	Phone     string   `json:"phone,omitempty"`
	Address   string   `json:"address,omitempty"`
	Notes     string   `json:"notes,omitempty"`
	CreatedAt UnixTime `json:"createdAt"`
}

// Loan represents a lending, giving, or borrowing transaction.
type Loan struct {
	ID                 int64     `json:"id"`
	BookInstanceID     int64     `json:"bookInstanceId"`
	ContactID          int64     `json:"contactId"`
	Type               string    `json:"type"`
	DateOut            UnixTime  `json:"dateOut"`
	ExpectedReturnDate *UnixTime `json:"expectedReturnDate,omitempty"`
	ActualReturnDate   *UnixTime `json:"actualReturnDate,omitempty"`
	Notes              string    `json:"notes,omitempty"`
	CreatedAt          UnixTime  `json:"createdAt"`
}
