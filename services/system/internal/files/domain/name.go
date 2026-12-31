package domain

// allowedExt は署名付き URL で上げる前に、名前の拡張子で早めに断る種類（11-FR-51）。
// 本当の種類は中身（マジックバイト）で確かめる（Detect）。ここは利用者への早い応答のため。
var allowedExt = map[string]bool{
	"pdf": true, "docx": true, "xlsx": true, "png": true, "jpg": true, "jpeg": true, "webp": true, "heic": true,
}

// CheckName は、アップロードの前に名前で断れるかを確かめる。マクロ付き（docm・xlsm）は ErrMacro、それ以外の未許可は ErrNotAllowed。
func CheckName(name string) error {
	switch e := ext(name); {
	case e == "docm" || e == "xlsm":
		return ErrMacro
	case !allowedExt[e]:
		return ErrNotAllowed
	}
	return nil
}
