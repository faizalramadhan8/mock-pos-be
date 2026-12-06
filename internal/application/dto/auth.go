package dto

type RegisterRequest struct {
	Email       string `json:"email" validate:"required,email"`
	Password    string `json:"password" validate:"required,min=8"`
	FullName    string `json:"fullname" validate:"required,min=3"`
	PhoneNumber string `json:"phone" validate:"omitempty"`
	Role        string `json:"role" validate:"omitempty,oneof=user admin superadmin cashier staff ecom_admin"`
	NIK         string `json:"nik" validate:"omitempty"`
	DateOfBirth string `json:"date_of_birth" validate:"omitempty"`
	// BranchID — wajib untuk admin/staff/cashier (satu cabang per
	// karyawan). Diabaikan untuk role lain.
	BranchID string `json:"branch_id" validate:"omitempty,uuid"`
}

type RegisterResponse struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	FullName string `json:"fullname"`
	Role     string `json:"role"`
}

// CustomerRegisterRequest — public register untuk customer ecom (Bu Santi
// 21 Jul 2026). Force role='user' di usecase. Password 6+ karakter (lebih
// friendly untuk customer non-tech vs staff 8+).
type CustomerRegisterRequest struct {
	FullName    string `json:"fullname" validate:"required,min=3"`
	Email       string `json:"email" validate:"required,email"`
	PhoneNumber string `json:"phone" validate:"required,min=8,max=20"`
	Password    string `json:"password" validate:"required,min=6"`
}

type LoginRequest struct {
	Email string `json:"email,omitempty" validate:"required,email"`
	// Hanya "wajib", tanpa panjang minimum (6 Des 2026). Dulu min=8, padahal
	// daftar customer menerima 6: customer bersandi 6-7 karakter tidak pernah
	// bisa login lagi. Aturan panjang milik saat MEMBUAT sandi, bukan saat
	// memakainya.
	Password          string `json:"password" validate:"required"`
	DeviceFingerprint string `json:"device_fingerprint" validate:"omitempty,max=100"`
}

// GoogleLoginRequest — tombol "Masuk dengan Google" (6 Des 2026). Credential =
// ID token dari Google Identity Services.
type GoogleLoginRequest struct {
	Credential        string `json:"credential" validate:"required,max=4096"`
	DeviceFingerprint string `json:"device_fingerprint" validate:"omitempty,max=100"`
}

type LoginResponse struct {
	AccessToken string       `json:"access_token"`
	ExpiresIn   int64        `json:"expires_in"`
	User        UserResponse `json:"user"`
}

// DevicePendingResponse is returned (HTTP 202) when a cashier/staff user
// tries to login from a device that hasn't been approved yet.
type DevicePendingResponse struct {
	DeviceID    string `json:"device_id"`
	Fingerprint string `json:"fingerprint"`
	Status      string `json:"status"`
}

type DeviceStatusResponse struct {
	Status      string `json:"status"`
	Fingerprint string `json:"fingerprint"`
}

type DeviceResponse struct {
	ID         string  `json:"id"`
	UserID     string  `json:"user_id"`
	Status     string  `json:"status"`
	Name       string  `json:"name,omitempty"`
	UserAgent  string  `json:"user_agent,omitempty"`
	ApprovedAt *string `json:"approved_at,omitempty"`
	LastUsedAt *string `json:"last_used_at,omitempty"`
	CreatedAt  string  `json:"created_at"`
}

type UserResponse struct {
	ID          string  `json:"id"`
	Email       string  `json:"email"`
	FullName    string  `json:"fullname"`
	Phone       string  `json:"phone,omitempty"`
	Role        string  `json:"role"`
	NIK         string  `json:"nik,omitempty"`
	DateOfBirth *string `json:"date_of_birth,omitempty"`
	IsActive    bool    `json:"is_active"`
	Initials    string  `json:"initials"`
	CreatedAt   string  `json:"created_at"`
	// Cabang karyawan (Tahap 2a). Kosong untuk superadmin dan customer.
	BranchID   string `json:"branch_id,omitempty"`
	BranchSlug string `json:"branch_slug,omitempty"`
	BranchName string `json:"branch_name,omitempty"`
}

type UserSessions struct {
	ID       string `json:"id"`
	FullName string `json:"fullname"`
	Role     string `json:"role,omitempty"`
	Email    string `json:"email,omitempty"`
	IsActive bool   `json:"is_active"`
	// Cabang karyawan. POS memakainya untuk mengarahkan ke
	// <cabang>.tbksanti.id/kasir dan menolak alamat cabang lain.
	BranchID   string `json:"branch_id,omitempty"`
	BranchSlug string `json:"branch_slug,omitempty"`
	BranchName string `json:"branch_name,omitempty"`
}

type UpdateUserRequest struct {
	FullName    string `json:"fullname" validate:"omitempty,min=3"`
	PhoneNumber string `json:"phone" validate:"omitempty"`
	Role        string `json:"role" validate:"omitempty,oneof=user admin superadmin cashier staff ecom_admin"`
	NIK         string `json:"nik" validate:"omitempty"`
	DateOfBirth string `json:"date_of_birth" validate:"omitempty"`
	// BranchID — nil = tidak diubah. Pindah cabang cukup ganti di sini.
	BranchID *string `json:"branch_id" validate:"omitempty,uuid"`
}

type ResetPasswordRequest struct {
	NewPassword string `json:"new_password" validate:"required,min=8"`
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password" validate:"required"`
	NewPassword     string `json:"new_password" validate:"required,min=6"`
}

// CustomerProfileUpdateRequest — self-service edit terbatas.
// Email + role + is_active TIDAK exposed (cegah escalation).
type CustomerProfileUpdateRequest struct {
	FullName    string `json:"fullname" validate:"omitempty,min=2,max=100"`
	PhoneNumber string `json:"phone" validate:"omitempty,min=8,max=20"`
}

// PasswordResetRequestOTP — trigger send OTP ke email (public endpoint).
type PasswordResetRequestOTP struct {
	Email string `json:"email" validate:"required,email"`
}

// PasswordResetConfirmOTP — verify OTP + set password baru.
type PasswordResetConfirmOTP struct {
	Email       string `json:"email" validate:"required,email"`
	OTP         string `json:"otp" validate:"required,len=6"`
	NewPassword string `json:"new_password" validate:"required,min=6"`
}
