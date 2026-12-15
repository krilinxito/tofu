package store

import (
	"context"
	"time"
)

// Phone is a phone that gets notifications by push (ADR 0014).
type Phone struct {
	Endpoint, Key, Auth, Device, Name string
	// PairedDevice is the paired device that registered it (ADR 0019):
	// revoking that device forgets the phone.
	PairedDevice string
	Created      int64
}

// PutPhone adds a phone, or updates it when it registers again.
func (s *Store) PutPhone(ctx context.Context, p Phone) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO phones (endpoint, key, auth, device, name, paired_device, created) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(endpoint) DO UPDATE SET key = excluded.key, auth = excluded.auth, device = excluded.device, name = excluded.name,
  paired_device = excluded.paired_device`,
		p.Endpoint, p.Key, p.Auth, p.Device, p.Name, p.PairedDevice, time.Now().Unix())
	return err
}

// DeletePhonesOf forgets the phones a paired device registered.
func (s *Store) DeletePhonesOf(ctx context.Context, device string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM phones WHERE paired_device = ? AND paired_device != ''`, device)
	return err
}

func (s *Store) DeletePhone(ctx context.Context, endpoint string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM phones WHERE endpoint = ?`, endpoint)
	return err
}

func (s *Store) Phones(ctx context.Context) ([]Phone, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT endpoint, key, auth, device, name, paired_device, created FROM phones ORDER BY created`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Phone
	for rows.Next() {
		var p Phone
		if err := rows.Scan(&p.Endpoint, &p.Key, &p.Auth, &p.Device, &p.Name, &p.PairedDevice, &p.Created); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
