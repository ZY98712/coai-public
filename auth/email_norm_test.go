package auth

import "testing"

func TestSameMailboxWrittenAnotherWay(t *testing.T) {
	for in, want := range map[string]string{
		"A.B.C+promo@Gmail.com":  "abc@gmail.com",
		"abc@googlemail.com":     "abc@gmail.com",
		"name+1@qq.com":          "name@qq.com",
		"first.last@outlook.com": "first.last@outlook.com",
		"+x@qq.com":              "+x@qq.com",
		"plain":                  "plain",
	} {
		if got := NormalizeEmail(in); got != want {
			t.Errorf("%s → %s, want %s", in, got, want)
		}
	}

	db := newTokenTestDB(t)
	if _, err := db.Exec(`ALTER TABLE auth ADD COLUMN email TEXT`); err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec(`UPDATE auth SET email = 'a.b.c@gmail.com' WHERE id = 1`)
	_, _ = db.Exec(`UPDATE auth SET email = 'name+old@qq.com' WHERE id = 2`)
	for _, taken := range []string{"abc@gmail.com", "A.BC+new@googlemail.com", "name@qq.com", "name+other@qq.com", "NAME+old@qq.com"} {
		if !IsEmailTaken(db, taken) {
			t.Errorf("%s is the same mailbox", taken)
		}
	}
	for _, free := range []string{"abd@gmail.com", "name2@qq.com", "na_e@qq.com", "abc@163.com"} {
		if IsEmailTaken(db, free) {
			t.Errorf("%s is another mailbox", free)
		}
	}
	_, _ = db.Exec(`UPDATE auth SET email = 'abc+2@gmail.com' WHERE id = 2`)
	if !sameMailbox(db, 1, 2) {
		t.Fatal("inviting yourself with another address")
	}
}
