import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { t } from '../lib/lang'
import { messageOf } from '../lib/problems'
import type { Project } from '../lib/types'
import { Button, Check } from '../ui/controls'
import { Dialog } from '../ui/overlay'

/** 把挑選的加進清單，前面加 / 才不會連別的資料夾裡同名的一起算。已經有的不重複。 */
export function withFiles(text: string, picked: string[]): string {
  const lines = text.split('\n').filter((line) => line.trim() !== '')
  return [...lines, ...picked.map((name) => `/${name}`).filter((line) => !lines.includes(line))].join('\n')
}

export function FileList({ files, chosen, onChange }: { files: string[]; chosen: string[]; onChange: (chosen: string[]) => void }) {
  return (
    <div className="checks files">
      {files.map((name) => (
        <Check key={name} checked={chosen.includes(name)} label={name} onChange={(on) => onChange(on ? [...chosen, name] : chosen.filter((x) => x !== name))} />
      ))}
    </div>
  )
}

/** 列出主資料夾裡 git 沒有收的檔案，挑要複製到新分支的。 */
export function PickFiles({ project, onPick, onClose }: { project: Project; onPick: (files: string[]) => void; onClose: () => void }) {
  const [files, setFiles] = useState<string[]>()
  const [wrong, setWrong] = useState('')
  const [chosen, setChosen] = useState<string[]>([])
  useEffect(() => {
    let stopped = false
    api.host.ignored(project.id).then(
      (got) => stopped || setFiles(got.files),
      (e) => stopped || setWrong(messageOf(e)),
    )
    return () => {
      stopped = true
    }
  }, [project.id])
  return (
    <Dialog
      title={t('挑選檔案')}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>{t('取消')}</Button>
          <Button tone="fill" disabled={chosen.length === 0} onClick={() => (onPick(chosen), onClose())}>
            {t('加入')}
          </Button>
        </>
      }
    >
      {wrong ? <p className="error">{wrong}</p> : !files ? <p>{t('讀取中')}</p> : files.length === 0 ? <p>{t('主資料夾裡沒有 git 忽略的檔案。')}</p> : <FileList files={files} chosen={chosen} onChange={setChosen} />}
    </Dialog>
  )
}
