import { TaskItem, TaskList } from '@tiptap/extension-list'
import { TableKit } from '@tiptap/extension-table'
import { Placeholder } from '@tiptap/extensions'
import Collaboration from '@tiptap/extension-collaboration'
import CollaborationCaret from '@tiptap/extension-collaboration-caret'
import { type Editor, EditorContent, useEditor, useEditorState } from '@tiptap/react'
import StarterKit from '@tiptap/starter-kit'
import clsx from 'clsx'
import { useEffect, useId, useRef, useState } from 'react'
import {
  Bold,
  Code,
  Info,
  Workflow,
  Columns3,
  Heading1,
  Heading2,
  Heading3,
  Italic,
  Link as LinkIcon,
  List,
  ListChecks,
  ListOrdered,
  Paperclip,
  MessageSquarePlus,
  type LucideIcon,
  Quote,
  Redo,
  SquareCode,
  SquareStack,
  Strikethrough,
  Table,
  TableProperties,
  ChartBar,
  Undo,
} from 'lucide-react'
import type { Attachment, Doc } from '../lib/api'
import { filesContent } from '../lib/attachments'
import type { CollabProvider, CollabUser } from '../lib/collab'
import { mermaidExample } from '../lib/mermaid'
import { blockExtensions } from './blocks'
import { embedExtensions } from './embeds'
import { MentionExtension } from './mention'
import { type Anchor, QuoteHighlight } from './quoteHighlight'

const starterKit = StarterKit.configure({ link: { openOnClick: false, autolink: true }, codeBlock: false })

const extensions = [
  starterKit,
  TaskList,
  TaskItem.configure({ nested: true }),
  TableKit.configure({ table: { resizable: false } }),
  Placeholder.configure({ placeholder: 'Write something…' }),
  MentionExtension,
  ...blockExtensions,
  ...embedExtensions,
]

const prose = 'prose prose-slate max-w-none prose-headings:tracking-tight prose-a:text-brand-600'

/** Read-only rendering of a page document. */
export function DocView({
  doc,
  anchors,
  onQuote,
  onAnchorClick,
}: {
  doc: Doc
  /** Comment threads whose quoted text is highlighted. */
  anchors?: Anchor[]
  /** When set, selecting text offers a button that passes the selection here. */
  onQuote?: (text: string) => void
  onAnchorClick?: (id: string) => void
}) {
  const anchorKey = anchors?.map((a) => a.id + '\u0000' + a.quote).join('\u0001') ?? ''
  const editor = useEditor(
    {
      extensions: anchors?.length ? [...extensions, QuoteHighlight.configure({ anchors })] : extensions,
      content: doc,
      editable: false,
      immediatelyRender: true,
    },
    [doc, anchorKey],
  )
  const wrap = useRef<HTMLDivElement>(null)
  const [pick, setPick] = useState<{ text: string; x: number; y: number } | null>(null)
  if (!onQuote && !onAnchorClick) return <EditorContent editor={editor} className={prose} data-testid="page-body" />

  const onMouseUp = () => {
    if (!onQuote) return
    const sel = window.getSelection()
    const box = wrap.current
    if (!sel || sel.isCollapsed || !box || !box.contains(sel.anchorNode) || !box.contains(sel.focusNode)) return setPick(null)
    const text = sel.toString().trim()
    if (!text) return setPick(null)
    const r = sel.getRangeAt(0).getBoundingClientRect()
    const b = box.getBoundingClientRect()
    setPick({ text: text.slice(0, 1000), x: r.left - b.left + r.width / 2, y: r.top - b.top })
  }
  const onClick = (e: React.MouseEvent) => {
    const id = (e.target as HTMLElement).closest('.comment-highlight')?.getAttribute('data-comment-id')
    if (id && onAnchorClick && window.getSelection()?.isCollapsed) onAnchorClick(id)
  }
  return (
    <div ref={wrap} className="relative" onMouseUp={onMouseUp} onClick={onClick}>
      <EditorContent editor={editor} className={prose} data-testid="page-body" />
      {pick && (
        <button
          type="button"
          className="absolute z-20 flex -translate-x-1/2 -translate-y-full items-center gap-1 rounded-md bg-slate-900 px-2 py-1 text-xs font-medium text-white shadow-lg hover:bg-slate-700"
          style={{ left: pick.x, top: pick.y - 6 }}
          onMouseDown={(e) => e.preventDefault()}
          onMouseUp={(e) => e.stopPropagation()}
          onClick={() => {
            onQuote?.(pick.text)
            setPick(null)
            window.getSelection()?.removeAllRanges()
          }}
        >
          <MessageSquarePlus className="size-3.5" aria-hidden /> Comment
        </button>
      )}
    </div>
  )
}

/** Uploads files and returns the stored attachments. */
export type Uploader = (files: File[]) => Promise<Attachment[]>

/**
 * Rich text editor. onChange receives the document on every change. With
 * upload set, files can be attached from the toolbar, pasted or dropped:
 * images appear in the text, other files as links.
 */
/** Editing with others: the document lives in the provider's Yjs doc, and undo only undoes your own changes. */
function collabExtensions(c: CollabProvider, user: CollabUser) {
  return [
    StarterKit.configure({ link: { openOnClick: false, autolink: true }, codeBlock: false, undoRedo: false }),
    ...extensions.slice(1),
    Collaboration.configure({ document: c.doc }),
    CollaborationCaret.configure({ provider: c, user }),
  ]
}

export function DocEditor({
  doc,
  onChange,
  compact,
  upload,
  collab,
  onEditor,
}: {
  doc: Doc
  onChange: (d: Doc) => void
  compact?: boolean
  upload?: Uploader
  /** Edit together with others through this provider; doc is then ignored. */
  collab?: { provider: CollabProvider; user: CollabUser }
  onEditor?: (e: Editor) => void
}) {
  const [uploadError, setUploadError] = useState<string | null>(null)
  const [uploading, setUploading] = useState(false)
  const insertFiles = useRef<(files: File[], pos?: number) => boolean>(() => false)
  const editor = useEditor({
    extensions: collab ? collabExtensions(collab.provider, collab.user) : extensions,
    content: collab ? undefined : doc,
    onCreate: ({ editor }) => onEditor?.(editor),
    autofocus: compact ? false : 'end',
    immediatelyRender: true,
    onUpdate: ({ editor }) => onChange(editor.getJSON() as Doc),
    editorProps: {
      handlePaste: (_view, event) => insertFiles.current(Array.from(event.clipboardData?.files ?? [])),
      handleDrop: (view, event) => {
        const files = Array.from((event as DragEvent).dataTransfer?.files ?? [])
        const at = view.posAtCoords({ left: event.clientX, top: event.clientY })
        return insertFiles.current(files, at?.pos)
      },
    },
  })
  // Paste and drop handlers are bound once; they call the latest version.
  useEffect(() => {
    insertFiles.current = (files, pos) => {
      const up = upload
      if (!up || files.length === 0) return false
      setUploadError(null)
      setUploading(true)
      up(files)
        .then((list) => {
          const content = filesContent(list)
          if (pos === undefined) editor.chain().focus().insertContent(content).run()
          else editor.chain().focus().insertContentAt(pos, content).run()
        })
        .catch((e: Error) => setUploadError(e.message))
        .finally(() => setUploading(false))
      return true
    }
  }, [editor, upload])
  return (
    <div className={clsx('rounded-lg border border-slate-200 bg-white', compact && 'editor-compact')}>
      <Toolbar editor={editor} onFiles={upload ? (files) => insertFiles.current(files) : undefined} />
      {(uploading || uploadError) && (
        <p role={uploadError ? 'alert' : 'status'} className={clsx('px-5 pt-2 text-sm', uploadError ? 'text-red-600' : 'text-slate-500')}>
          {uploadError ?? 'Uploading…'}
        </p>
      )}
      <EditorContent editor={editor} className={clsx(prose, 'px-5 py-4')} data-testid="page-editor" />
    </div>
  )
}

function Toolbar({ editor, onFiles }: { editor: Editor; onFiles?: (files: File[]) => void }) {
  const fileInputId = useId()
  // Re-render the toolbar when the selection or marks change.
  const state = useEditorState({
    editor,
    selector: ({ editor: e }) => ({
      bold: e.isActive('bold'),
      italic: e.isActive('italic'),
      strike: e.isActive('strike'),
      code: e.isActive('code'),
      h1: e.isActive('heading', { level: 1 }),
      h2: e.isActive('heading', { level: 2 }),
      h3: e.isActive('heading', { level: 3 }),
      bullet: e.isActive('bulletList'),
      ordered: e.isActive('orderedList'),
      task: e.isActive('taskList'),
      quote: e.isActive('blockquote'),
      codeBlock: e.isActive('codeBlock') && !e.isActive('codeBlock', { language: 'mermaid' }),
      diagram: e.isActive('codeBlock', { language: 'mermaid' }),
      callout: e.isActive('callout'),
      link: e.isActive('link'),
      canUndo: e.can().undo(),
      canRedo: e.can().redo(),
    }),
  })
  const c = () => editor.chain().focus()

  // Insert an embed after a selected embed instead of replacing it.
  function embed(type: string) {
    const sel = editor.state.selection
    if ('node' in sel && sel.node) c().insertContentAt(sel.to, { type }).run()
    else c().insertContent({ type }).run()
  }

  function insertDiagram() {
    if (state.diagram) return
    const { from, to, empty } = editor.state.selection
    const code = empty ? mermaidExample : editor.state.doc.textBetween(from, to, '\n')
    c()
      .insertContent({ type: 'codeBlock', attrs: { language: 'mermaid' }, content: [{ type: 'text', text: code }] })
      .run()
  }

  function setLink() {
    const prev = editor.getAttributes('link').href as string | undefined
    const url = window.prompt('Link URL', prev ?? 'https://')
    if (url === null) return
    if (url === '') c().extendMarkRange('link').unsetLink().run()
    else c().extendMarkRange('link').setLink({ href: url }).run()
  }

  const groups: { label: string; icon: LucideIcon; active?: boolean; disabled?: boolean; run: () => void }[][] = [
    [
      { label: 'Heading 1', icon: Heading1, active: state.h1, run: () => c().toggleHeading({ level: 1 }).run() },
      { label: 'Heading 2', icon: Heading2, active: state.h2, run: () => c().toggleHeading({ level: 2 }).run() },
      { label: 'Heading 3', icon: Heading3, active: state.h3, run: () => c().toggleHeading({ level: 3 }).run() },
    ],
    [
      { label: 'Bold', icon: Bold, active: state.bold, run: () => c().toggleBold().run() },
      { label: 'Italic', icon: Italic, active: state.italic, run: () => c().toggleItalic().run() },
      { label: 'Strikethrough', icon: Strikethrough, active: state.strike, run: () => c().toggleStrike().run() },
      { label: 'Inline code', icon: Code, active: state.code, run: () => c().toggleCode().run() },
      { label: 'Link', icon: LinkIcon, active: state.link, run: setLink },
    ],
    [
      { label: 'Bullet list', icon: List, active: state.bullet, run: () => c().toggleBulletList().run() },
      { label: 'Numbered list', icon: ListOrdered, active: state.ordered, run: () => c().toggleOrderedList().run() },
      { label: 'Checklist', icon: ListChecks, active: state.task, run: () => c().toggleTaskList().run() },
      { label: 'Quote', icon: Quote, active: state.quote, run: () => c().toggleBlockquote().run() },
      { label: 'Code block', icon: SquareCode, active: state.codeBlock, run: () => c().toggleCodeBlock().run() },
      { label: 'Callout', icon: Info, active: state.callout, run: () => c().toggleCallout().run() },
      { label: 'Mermaid diagram', icon: Workflow, active: state.diagram, run: insertDiagram },
      {
        label: 'Table',
        icon: Table,
        run: () => c().insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run(),
      },
    ],
    [
      { label: 'Embed item', icon: SquareStack, run: () => embed('itemEmbed') },
      { label: 'Embed item list', icon: TableProperties, run: () => embed('itemList') },
      { label: 'Embed board', icon: Columns3, run: () => embed('boardEmbed') },
      { label: 'Embed chart', icon: ChartBar, run: () => embed('itemChart') },
      ...(onFiles ? [{ label: 'Attach image or file', icon: Paperclip, run: () => document.getElementById(fileInputId)?.click() }] : []),
    ],
    [
      { label: 'Undo', icon: Undo, disabled: !state.canUndo, run: () => c().undo().run() },
      { label: 'Redo', icon: Redo, disabled: !state.canRedo, run: () => c().redo().run() },
    ],
  ]

  return (
    <div className="sticky top-0 z-10 flex flex-wrap items-center gap-1 border-b border-slate-200 bg-white/95 px-2 py-1.5 backdrop-blur">
      {groups.map((g, i) => (
        <div key={i} className="flex items-center gap-0.5 border-r border-slate-200 pr-1 last:border-0">
          {g.map(({ label, icon: Icon, active, disabled, run }) => (
            <button
              key={label}
              type="button"
              title={label}
              aria-label={label}
              aria-pressed={active}
              disabled={disabled}
              // Keep focus (and the selection) in the editor while clicking.
              onMouseDown={(e) => e.preventDefault()}
              onClick={run}
              className={clsx(
                'rounded p-1.5 text-slate-600 hover:bg-slate-100 disabled:opacity-40',
                active && 'bg-brand-50 text-brand-700',
              )}
            >
              <Icon className="size-4" aria-hidden />
            </button>
          ))}
        </div>
      ))}
      {onFiles && (
        <input
          id={fileInputId}
          type="file"
          multiple
          hidden
          aria-label="Attach image or file"
          onChange={(e) => {
            onFiles(Array.from(e.target.files ?? []))
            e.target.value = ''
          }}
        />
      )}
    </div>
  )
}
