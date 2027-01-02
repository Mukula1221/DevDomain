package tray

// Terminal 開一個終端機執行 command。檔案放在 folder，name 會變成檔名，只能有英數字和 . _ - @。
func Terminal(folder, name string, command []string) error {
	file, err := script(folder, name+".cmd", batch(name, command))
	if err != nil {
		return err
	}
	return Open(file)
}
