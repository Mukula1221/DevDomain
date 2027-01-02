package upgrade

import "devdomain/lang"

// 這個檔案是寫進 log 的話，只有中文和英文。畫面上看得到的寫在用到的地方。

func began(from, to string) *lang.Text { return lang.T("從{from}更新到{to}", from, to) }

func failed(version string, why error) *lang.Text {
	return lang.T("更新到{version}失敗：{why}", version, why)
}

func notPulled(why error) *lang.Text {
	return lang.T("無法下載 image，將在這台電腦建立：{why}", why)
}

func notPublished() *lang.Text { return lang.T("這個版本未提供") }

func notSaved(why error) *lang.Text { return lang.T("備份設定失敗：{why}", why) }

func goingBack(from string, why error) *lang.Text {
	return lang.T("新版無法啟動，還原到{from}：{why}", from, why)
}

func notStarted(why error) *lang.Text { return lang.T("伺服器未重新啟動：{why}", why) }

func notTidied(why error) *lang.Text { return lang.T("無法清除舊檔案：{why}", why) }

func finished() *lang.Text { return lang.T("更新完成") }
