package internal

type User struct {
	ID       int
	Name     string
	Login    string
	Password string
	Email    string
}

type RegisterInput struct {
	Name     string
	Login    string
	Password string
	Email    string
}

type UserFromDB struct {
	ID    int
	Name  string
	Login string
	Email string
}
