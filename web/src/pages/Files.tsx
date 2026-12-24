import { useQuery } from '@tanstack/react-query'
import { CornerLeftUp, Download, File as FileIcon, FilePlus2, Folder, FolderOpen, FolderPlus, Pencil, Trash2, Upload } from 'lucide-react'
import { type DragEvent, type FormEvent, useRef, useState } from 'react'
import { useSearchParams } from 'react-router'
import { Button, Card, Dialog, Empty, Field, IconButton, Loaded, Meter, PageHeader, Table, useConfirm, useToast } from '../components/ui'
import { api, ApiError, type FileEntry, upload } from '../lib/api'
import { bytes, dateTime, joinPath, parentPath } from '../lib/format'
import { useAction } from '../lib/hooks'
import { useI18n } from '../lib/i18n'

type NameRequest = { kind: 'folder' | 'file' } | { kind: 'rename'; entry: FileEntry }

export function FilesPage() {
  const { t, errorText } = useI18n()
  const toast = useToast()
  const confirm = useConfirm()
  const [params, setParams] = useSearchParams()
  const path = params.get('path') ?? ''
  const [hidden, setHidden] = useState(false)
  const [naming, setNaming] = useState<NameRequest | null>(null)
  const [editing, setEditing] = useState<string | null>(null)
  const [progress, setProgress] = useState<{ name: string; share: number } | null>(null)
  const [dragging, setDragging] = useState(false)
  const picker = useRef<HTMLInputElement>(null)
  const q = useQuery({
    queryKey: ['files', path],
    queryFn: () => api.get<{ path: string; entries: FileEntry[] }>(`/files?path=${encodeURIComponent(path)}`),
  })
  const dir = q.data?.path ?? path
  const go = (p: string) => setParams({ path: p })
  const refresh = [['files']]
  const remove = useAction((name: string) => api.delete(`/files?path=${encodeURIComponent(joinPath(dir, name))}`), { refresh, success: t('done') })

  const send = async (files: File[]) => {
    let count = 0
    for (const file of files) {
      const onProgress = (share: number) => setProgress({ name: file.name, share })
      onProgress(0)
      try {
        try {
          await upload(dir, file, false, onProgress)
        } catch (e) {
          if (!(e instanceof ApiError) || e.code !== 'file_exists') throw e
          if (!(await confirm({ title: t('overwrite_title', { name: file.name }), body: t('overwrite_body'), action: t('overwrite'), danger: true }))) continue
          await upload(dir, file, true, onProgress)
        }
        count++
      } catch (e) {
        toast(`${file.name}: ${errorText(e)}`, 'error')
      }
    }
    setProgress(null)
    if (count > 0) toast(t('uploaded', { n: count }))
    void q.refetch()
  }
  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    setDragging(false)
    if (!progress) void send([...e.dataTransfer.files])
  }
  const askRemove = async (f: FileEntry) => {
    if (await confirm({ title: t('delete_title', { name: f.name }), body: t('delete_body'), action: t('delete'), danger: true })) remove.mutate(f.name)
  }
  const crumbs = dir.split('/').filter(Boolean)

  return (
    <div
      onDragOver={(e) => {
        e.preventDefault()
        setDragging(true)
      }}
      onDragLeave={(e) => !e.currentTarget.contains(e.relatedTarget as Node) && setDragging(false)}
      onDrop={onDrop}
    >
      <PageHeader title={t('nav_files')}>
        <Button icon={FilePlus2} onClick={() => setNaming({ kind: 'file' })}>{t('new_file')}</Button>
        <Button icon={FolderPlus} onClick={() => setNaming({ kind: 'folder' })}>{t('new_folder')}</Button>
        <Button variant="primary" icon={Upload} busy={progress !== null} onClick={() => picker.current?.click()}>{t('upload')}</Button>
        <input ref={picker} type="file" multiple hidden onChange={(e) => { const list = [...(e.target.files ?? [])]; e.target.value = ''; void send(list) }} />
      </PageHeader>
      <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
        <nav aria-label={t('nav_files')} className="flex min-w-0 flex-wrap items-center font-mono text-xs">
          <button type="button" className="rounded px-1.5 py-1 hover:bg-raised" onClick={() => go('/')}>/</button>
          {crumbs.map((c, i) => {
            const target = `/${crumbs.slice(0, i + 1).join('/')}`
            return <span key={target}>{i > 0 && <span className="text-muted">/</span>}<button type="button" className="rounded px-1.5 py-1 hover:bg-raised" onClick={() => go(target)}>{c}</button></span>
          })}
        </nav>
        <label className="flex items-center gap-2 text-muted"><input type="checkbox" checked={hidden} onChange={(e) => setHidden(e.target.checked)} />{t('hidden_files')}</label>
      </div>
      {progress && (
        <Card className="mb-3 p-4">
          <p className="mb-2 truncate">{t('uploading', { name: progress.name })} · {Math.round(progress.share * 100)}%</p>
          <div className="[&_.bg-bad]:bg-series-1 [&_.bg-warn]:bg-series-1"><Meter value={progress.share * 100} label={progress.name} /></div>
        </Card>
      )}
      <Card className={dragging ? 'outline-2 outline-series-1 outline-dashed' : ''}>
        {dragging && <p className="border-b px-4 py-3 text-center font-medium">{t('drop_here')}</p>}
        <Loaded query={q}>
          {({ entries }) => {
            const list = entries.filter((f) => hidden || !f.name.startsWith('.'))
            return (
              <>
                <Table head={<><th>{t('name')}</th><th className="text-right!">{t('size')}</th><th className="max-sm:hidden">{t('modified')}</th><th><span className="sr-only">{t('actions')}</span></th></>}>
                  {dir !== '/' && (
                    <tr>
                      <td colSpan={4}><button type="button" className="flex items-center gap-3 text-muted hover:text-ink" onClick={() => go(parentPath(dir))}><CornerLeftUp className="size-4" />{t('parent_folder')}</button></td>
                    </tr>
                  )}
                  {list.map((f) => {
                    const full = joinPath(dir, f.name)
                    const Icon = f.dir ? Folder : FileIcon
                    return (
                      <tr key={f.name}>
                        <td className="max-w-[38vw] sm:max-w-md">
                          <button type="button" className="flex max-w-full items-center gap-3 text-left hover:underline" onClick={() => (f.dir ? go(full) : setEditing(full))}>
                            <Icon className={`size-4 shrink-0 ${f.dir ? 'text-series-1' : 'text-muted'}`} />
                            <span className="truncate">{f.name}{f.link && <span className="text-muted"> → {f.link}</span>}</span>
                          </button>
                        </td>
                        <td className="text-right whitespace-nowrap text-muted tabular-nums">{f.dir ? '–' : bytes(f.size)}</td>
                        <td className="whitespace-nowrap text-muted tabular-nums max-sm:hidden">{dateTime(f.modified)}</td>
                        <td>
                          <div className="flex justify-end">
                            <a href={`/api/files/download?path=${encodeURIComponent(full)}`} download aria-label={`${t('download')}: ${f.name}`} title={t('download')} className="inline-grid size-9 place-items-center rounded-lg text-muted hover:bg-raised hover:text-ink"><Download className="size-4" /></a>
                            <IconButton label={`${t('rename')}: ${f.name}`} icon={Pencil} onClick={() => setNaming({ kind: 'rename', entry: f })} />
                            <IconButton label={`${t('delete')}: ${f.name}`} icon={Trash2} busy={remove.isPending && remove.variables === f.name} onClick={() => void askRemove(f)} />
                          </div>
                        </td>
                      </tr>
                    )
                  })}
                </Table>
                {list.length === 0 && <Empty icon={FolderOpen} title={t('folder_empty')}>{t('drop_hint')}</Empty>}
              </>
            )
          }}
        </Loaded>
      </Card>
      {naming && <NameDialog request={naming} dir={dir} onClose={() => setNaming(null)} onFile={setEditing} />}
      {editing && <Editor key={editing} path={editing} onClose={() => { setEditing(null); void q.refetch() }} />}
    </div>
  )
}

function NameDialog({ request, dir, onClose, onFile }: { request: NameRequest; dir: string; onClose: () => void; onFile: (path: string) => void }) {
  const { t } = useI18n()
  const [name, setName] = useState(request.kind === 'rename' ? request.entry.name : '')
  const target = joinPath(dir, name)
  const save = useAction(
    () => {
      if (request.kind === 'rename') return api.post('/files/rename', { from: joinPath(dir, request.entry.name), to: target })
      if (request.kind === 'folder') return api.post('/files/mkdir', { path: target })
      return api.put('/files/text', { path: target, content: '', modified: 0 })
    },
    { refresh: [['files']], onSuccess: () => { onClose(); if (request.kind === 'file') onFile(target) } },
  )
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate()
  }
  const title = t(request.kind === 'folder' ? 'new_folder' : request.kind === 'file' ? 'new_file' : 'rename')
  return (
    <Dialog title={title} onClose={onClose} footer={<><Button onClick={onClose}>{t('cancel')}</Button><Button type="submit" form="name" variant="primary" busy={save.isPending}>{t('save')}</Button></>}>
      <form id="name" onSubmit={submit}><Field label={t(request.kind === 'rename' ? 'new_name' : 'name')} value={name} onChange={(e) => setName(e.target.value)} pattern="[^\/]+" required autoFocus /></form>
    </Dialog>
  )
}

export function Editor({ path, onClose }: { path: string; onClose: () => void }) {
  const { t } = useI18n()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<string | null>(null)
  const q = useQuery({
    queryKey: ['text', path],
    queryFn: () => api.get<{ content: string; modified: number }>(`/files/text?path=${encodeURIComponent(path)}`),
    gcTime: 0,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
  })
  const [modified, setModified] = useState<number | null>(null)
  const [saved, setSaved] = useState<string | null>(null)
  const original = saved ?? q.data?.content ?? ''
  const dirty = draft !== null && draft !== original
  const save = useAction((content: string) => api.put<{ modified: number }>('/files/text', { path, content, modified: modified ?? q.data?.modified }), {
    success: t('saved'),
    onSuccess: (r, content) => {
      setModified(r.modified)
      setSaved(content)
    },
  })
  const close = async () => {
    if (!dirty || (await confirm({ title: t('unsaved_title'), body: t('unsaved_body'), action: t('discard'), danger: true }))) onClose()
  }
  return (
    <Dialog
      wide
      title={path}
      onClose={() => void close()}
      footer={
        <>
          <a href={`/api/files/download?path=${encodeURIComponent(path)}`} download className="mr-auto inline-flex h-9 items-center gap-2 text-muted hover:text-ink"><Download className="size-4" />{t('download')}</a>
          <Button onClick={() => void close()}>{t('close')}</Button>
          <Button variant="primary" disabled={!dirty} busy={save.isPending} onClick={() => draft !== null && save.mutate(draft)}>{t('save')}</Button>
        </>
      }
    >
      <Loaded query={q}>
        {(file) => (
          <textarea
            aria-label={path}
            value={draft ?? file.content}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 's' && (e.metaKey || e.ctrlKey)) {
                e.preventDefault()
                if (dirty && !save.isPending) save.mutate(draft)
              }
            }}
            spellCheck={false}
            className="h-[60dvh] w-full resize-none rounded-xl border bg-page p-4 font-mono text-xs leading-5 whitespace-pre"
          />
        )}
      </Loaded>
    </Dialog>
  )
}
