import { Building2, CircleCheck, CircleX, EllipsisVertical, Gem, Info, Pencil, Plus, Trash2, TriangleAlert, Users } from 'lucide-react'
import { useState } from 'react'
import { Button, IconButton } from '../../ui/Button.tsx'
import { Badge, Bar, Card, CardHead, Details, Note, Table, Tile } from '../../ui/display.tsx'
import { Field, Segmented, Select, Switch, TextArea } from '../../ui/form.tsx'
import { Menu, MenuItem } from '../../ui/Menu.tsx'
import { Modal } from '../../ui/Modal.tsx'
import { Page } from '../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../ui/states.tsx'
import { BTN, type Tone } from '../../ui/styles.ts'
import { toast } from '../../ui/toast.ts'
import { useSubmit } from '../../ui/useSubmit.ts'

const tones: Tone[] = ['teal', 'sky', 'emerald', 'amber', 'violet', 'rose', 'slate']
type Row = { id: string; name: string; tone: Tone; status: string }
const rows: Row[] = [{ id: '1', name: 'First row', tone: 'emerald', status: 'Active' }, { id: '2', name: 'Second row', tone: 'amber', status: 'Waiting' }]

/** Local only: every kit part on one page, to compare with the demo. */
export default function KitPage() {
  const [on, setOn] = useState(true)
  const [tab, setTab] = useState<'one' | 'two'>('one')
  const [open, setOpen] = useState(false)

  return (
    <Page title="Component kit" sub="Local only" crumbs={[['Platform', '/'], ['Kit']]} actions={<Button kind="primary" icon={Plus} onClick={() => setOpen(true)}>Open a form</Button>}>
      <div className="space-y-6">
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          <Tile icon={Building2} tone="teal" label="A tile" value="12" sub="+2" />
          <Tile icon={Gem} tone="violet" label="A tile you can click" value="4" onClick={() => toast('Clicked', 'This is a toast.')} />
          <Tile icon={Users} tone="sky" label="Another" value="31" />
          <Tile icon={TriangleAlert} tone="rose" label="Trouble" value="1" />
        </div>
        <Card className="space-y-4 p-5">
          <div className="flex flex-wrap gap-2">{(Object.keys(BTN) as (keyof typeof BTN)[]).map((k) => <Button key={k} kind={k} icon={Plus}>{k}</Button>)}<Button disabled>disabled</Button><IconButton icon={Pencil} label="Edit" /></div>
          <div className="flex flex-wrap gap-2">{tones.map((x) => <Badge key={x} tone={x} icon={CircleCheck}>{x}</Badge>)}</div>
          <div className="flex flex-wrap items-center gap-4"><Switch on={on} onChange={setOn} label="A switch" /><Segmented label="Tabs" value={tab} onChange={setTab} options={[['one', 'One', 3], ['two', 'Two']]} /></div>
          <Bar pct={62} label="Progress" />
          <div className="grid gap-3 sm:grid-cols-2"><Note icon={Info}>For information</Note><Note tone="amber" icon={TriangleAlert}>A warning</Note><Note tone="rose" icon={CircleX}>An error</Note><Note tone="emerald" icon={CircleCheck}>All good</Note></div>
          <Details items={[['Plan', 'Clinic'], ['Since', '11 Dec 2026']]} />
        </Card>
        <Card>
          <CardHead title="A table" sub="With a menu on each row" right={<Badge tone="teal">2</Badge>} />
          <Table rows={rows} rowKey={(r) => r.id} columns={[
            { head: 'Name', cell: (r) => r.name },
            { head: 'Status', cell: (r) => <Badge tone={r.tone}>{r.status}</Badge> },
            { head: '', right: true, cell: (r) => (
              <Menu label={`Actions for ${r.name}`} className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 dark:hover:bg-slate-800" trigger={<EllipsisVertical className="h-4 w-4" />}>
                {(close) => (<><MenuItem icon={Pencil} onClick={close}>Edit</MenuItem><MenuItem icon={Trash2} danger onClick={close}>Delete</MenuItem></>)}
              </Menu>
            ) },
          ]} />
        </Card>
        <div className="grid gap-4 lg:grid-cols-2"><Card><Empty title="Empty" text="Nothing here yet." /></Card><Card><Loading /></Card><Card><Failed onRetry={() => toast('Tried again')} /></Card><Card><NoAccess /></Card></div>
      </div>
      {open && <Sample onClose={() => setOpen(false)} />}
    </Page>
  )
}

function Sample({ onClose }: { onClose: () => void }) {
  const submit = useSubmit()
  const [name, setName] = useState('')
  const send = () => {
    if (!name.trim()) return submit.fail({ name: 'This is required.' })
    void submit.run(async () => { toast('Saved', name); onClose() })
  }
  return (
    <Modal title="A form" sub="Press Save with the name empty to see the error." icon={Pencil} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Name" required value={name} onChange={(e) => setName(e.target.value)} error={submit.fields.name} />
        <Select label="Plan" options={[['a', 'Clinic'], ['b', 'Hospital']]} />
        <TextArea full label="Notes" hint="Optional" />
      </div>
    </Modal>
  )
}
