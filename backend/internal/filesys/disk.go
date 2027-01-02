package filesys

// Disk 是一個磁碟的空間，單位是 byte。
type Disk struct {
	Name  string `json:"name"` // Windows 是 C: 這種，其他系統是空白
	Free  int64  `json:"free"` // 目前的使用者還能用多少，可能比磁碟真的剩下的少
	Total int64  `json:"total"`
}
