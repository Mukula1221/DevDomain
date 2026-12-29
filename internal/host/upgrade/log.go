package upgrade

import "devdomain/lang"

// 這個檔案是寫進 log 的話，只有中文和英文。畫面上看得到的寫在用到的地方。

func began(from, to string) *lang.Text { return lang.T("從{from}更新到{to}", from, to) }

func failed(version string, why error) *lang.Text {
	return lang.T("更新到{version}沒有成功：{why}", version, why)
}

func notPulled(why error) *lang.Text {
	return lang.T("下載不到現成的 image，會在這台電腦建立：{why}", why)
}

func notPublished() *lang.Text { return lang.T("這一版沒有放現成的") }

func notSaved(why error) *lang.Text { return lang.T("設定沒有備份成功：{why}", why) }

func goingBack(from string, why error) *lang.Text {
	return lang.T("新版起不來，換回{from}：{why}", from, why)
}

func notStarted(why error) *lang.Text { return lang.T("伺服器沒有重新啟動：{why}", why) }

func notTidied(why error) *lang.Text { return lang.T("舊的檔案沒有清乾淨：{why}", why) }

func finished() *lang.Text { return lang.T("更新好了") }
