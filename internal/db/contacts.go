package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/models"
)

// ContactRepository provides database operations for contacts.
type ContactRepository struct {
	db *DB
}

// NewContactRepository returns a ContactRepository backed by the given DB.
func NewContactRepository(db *DB) *ContactRepository {
	return &ContactRepository{db: db}
}

// Create inserts a new contact and returns its ID.
func (r *ContactRepository) Create(ctx context.Context, contact *models.Contact) (int64, error) {
	if contact.CreatedAt.Time.IsZero() {
		contact.CreatedAt = models.Now()
	}

	result, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO contacts (name, email, phone, address, notes, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		contact.Name,
		nullString(contact.Email),
		nullString(contact.Phone),
		nullString(contact.Address),
		nullString(contact.Notes),
		contact.CreatedAt,
	)
	if err != nil {
		return 0, fmt.Errorf("inserting contact: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("getting last insert id: %w", err)
	}
	contact.ID = id
	return id, nil
}

// GetByID retrieves a single contact by ID.
func (r *ContactRepository) GetByID(ctx context.Context, id int64) (*models.Contact, error) {
	var c models.Contact
	var email, phone, address, notes sql.NullString

	err := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, name, email, phone, address, notes, created_at
		FROM contacts WHERE id = ?`, id).Scan(
		&c.ID, &c.Name, &email, &phone, &address, &notes, &c.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning contact: %w", err)
	}

	c.Email = email.String
	c.Phone = phone.String
	c.Address = address.String
	c.Notes = notes.String
	return &c, nil
}

// List retrieves contacts with pagination (limit/offset). Returns the contacts and total count.
func (r *ContactRepository) List(ctx context.Context, limit, offset int) ([]models.Contact, int, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}

	var total int
	if err := r.db.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM contacts`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting contacts for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, name, email, phone, address, notes, created_at
		FROM contacts ORDER BY id LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing contacts (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()

	var contacts []models.Contact
	for rows.Next() {
		var c models.Contact
		var email, phone, address, notes sql.NullString

		if err := rows.Scan(&c.ID, &c.Name, &email, &phone, &address, &notes, &c.CreatedAt); err != nil {
			return nil, 0, fmt.Errorf("scanning contact row: %w", err)
		}
		c.Email = email.String
		c.Phone = phone.String
		c.Address = address.String
		c.Notes = notes.String
		contacts = append(contacts, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating contact rows: %w", err)
	}
	return contacts, total, nil
}

// Update modifies an existing contact.
func (r *ContactRepository) Update(ctx context.Context, contact *models.Contact) error {
	result, err := r.db.Writer().ExecContext(ctx,
		`UPDATE contacts SET name = ?, email = ?, phone = ?, address = ?, notes = ?
		WHERE id = ?`,
		contact.Name,
		nullString(contact.Email),
		nullString(contact.Phone),
		nullString(contact.Address),
		nullString(contact.Notes),
		contact.ID,
	)
	if err != nil {
		return fmt.Errorf("updating contact: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("contact %d: %w", contact.ID, ErrNotFound)
	}
	return nil
}

// Delete removes a contact by ID.
func (r *ContactRepository) Delete(ctx context.Context, id int64) error {
	result, err := r.db.Writer().ExecContext(ctx, "DELETE FROM contacts WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("deleting contact: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("contact %d: %w", id, ErrNotFound)
	}
	return nil
}
