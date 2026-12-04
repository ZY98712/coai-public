package auth

import (
	"chat/gift"
	"chat/globals"
	"database/sql"
)

type GiftResponse struct {
	Cert     bool `json:"cert"`
	Teenager bool `json:"teenager"`
}

func (u *User) HasPackage(db *sql.DB, _t string) bool {
	var count int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM package where user_id = ? AND type = ?`, u.ID, _t).Scan(&count); err != nil {
		return false
	}

	return count > 0
}

func (u *User) HasCertPackage(db *sql.DB) bool {
	return u.HasPackage(db, "cert")
}

func (u *User) HasTeenagerPackage(db *sql.DB) bool {
	return u.HasPackage(db, "teenager")
}

func NewPackage(db *sql.DB, user *User, _t string) bool {
	id := user.GetID(db)

	var count int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM package where user_id = ? AND type = ?`, id, _t).Scan(&count); err != nil {
		return false
	}

	if count > 0 {
		return false
	}

	_ = globals.QueryRowDb(db, `INSERT INTO package (user_id, type) VALUES (?, ?)`, id, _t)
	return true
}

func NewCertPackage(db *sql.DB, user *User) bool {
	res := NewPackage(db, user, "cert")
	if !res {
		return false
	}

	if !user.IncreaseQuota(db, 50) {
		return false
	}
	gift.Record(db, user.GetID(db), gift.Package, 50)
	return true
}

func NewTeenagerPackage(db *sql.DB, user *User) bool {
	res := NewPackage(db, user, "teenager")
	if !res {
		return false
	}

	if !user.IncreaseQuota(db, 150) {
		return false
	}
	gift.Record(db, user.GetID(db), gift.Package, 150)
	return true
}

func RefreshPackage(db *sql.DB, user *User) *GiftResponse {
	if !useDeeptrain() {
		return nil
	}

	resp := Cert(user.Username)
	if resp == nil || resp.Status == false {
		return nil
	}

	if resp.Cert {
		NewCertPackage(db, user)
	}
	if resp.Teenager {
		NewTeenagerPackage(db, user)
	}

	return &GiftResponse{
		Cert:     resp.Cert,
		Teenager: resp.Teenager,
	}
}
