import { useQuery } from '@tanstack/react-query'
import { CircuitBoard } from 'lucide-react'
import { useState } from 'react'
import { Card, Empty, Loaded, PageHeader, Segmented, useConfirm } from '../components/ui'
import { api, type Pin } from '../lib/api'
import { header } from '../lib/header'
import { useAction } from '../lib/hooks'
import { useI18n } from '../lib/i18n'
import type { MessageKey } from '../lib/messages'

const modeKey: Record<Pin['mode'], MessageKey> = { input: 'gpio_input', output: 'gpio_output', none: 'gpio_none', alt: 'gpio_alt' }

export function GpioPage() {
  const { t } = useI18n()
  const [selected, setSelected] = useState<number | null>(null)
  const q = useQuery({ queryKey: ['gpio'], queryFn: () => api.get<Pin[]>('/gpio'), refetchInterval: 1000 })
  return (
    <>
      <PageHeader title="GPIO" help={t('gpio_help')} />
      <Loaded query={q}>
        {(pins) => {
          const byGpio = new Map(pins.map((p) => [p.gpio, p]))
          const slot = selected === null ? undefined : header[selected]
          const pin = typeof slot === 'number' ? byGpio.get(slot) : undefined
          return (
            <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_340px]">
              <Card className="p-3 sm:p-5">
                <ol className="mx-auto grid max-w-xl grid-cols-2 gap-x-2 gap-y-0.5">
                  {header.map((s, i) => <Slot key={i} index={i} slot={s} pin={typeof s === 'number' ? byGpio.get(s) : undefined} selected={selected === i} onSelect={() => setSelected(i)} />)}
                </ol>
              </Card>
              <Card className="lg:sticky lg:top-8">
                {selected === null ? (
                  <Empty icon={CircuitBoard} title={t('gpio_select')} />
                ) : pin ? (
                  <Panel key={pin.gpio} pin={pin} physical={selected + 1} />
                ) : (
                  <div className="p-4"><h2 className="text-base font-semibold">{slot}</h2><p className="mt-1 text-muted">{t('gpio_physical', { n: selected + 1 })}. {t('gpio_power')}</p></div>
                )}
              </Card>
            </div>
          )
        }}
      </Loaded>
    </>
  )
}

function Slot({ index, slot, pin, selected, onSelect }: { index: number; slot: number | string; pin?: Pin; selected: boolean; onSelect: () => void }) {
  const { t } = useI18n()
  const left = index % 2 === 0
  const high = pin?.level === 'high'
  const color = slot === '5V' ? 'border-bad bg-bad/20' : slot === '3V3' ? 'border-warn bg-warn/20' : slot === 'GND' ? 'border-muted bg-muted' : high ? 'border-series-1 bg-series-1' : 'border-series-1 bg-transparent'
  return (
    <li>
      <button type="button" aria-pressed={selected} onClick={onSelect} className={`flex h-8 w-full items-center gap-2 rounded-lg px-1.5 transition hover:bg-raised aria-pressed:bg-raised aria-pressed:ring-1 aria-pressed:ring-series-1 ${left ? 'text-right' : 'flex-row-reverse text-left'}`}>
        <span className="min-w-0 flex-1 truncate">
          <span className={pin ? 'font-medium' : 'text-muted'}>{typeof slot === 'number' ? `GPIO${slot}` : slot}</span>
          {pin && <span className="ml-2 hidden text-xs text-muted sm:inline">{pin.mode === 'alt' ? pin.function : t(modeKey[pin.mode])}{pin.level && ` · ${pin.level === 'high' ? 1 : 0}`}</span>}
        </span>
        <span className="w-5 text-center font-mono text-[10px] text-muted">{index + 1}</span>
        <span className={`size-4 shrink-0 rounded-full border-2 ${color}`} />
      </button>
    </li>
  )
}

function Panel({ pin, physical }: { pin: Pin; physical: number }) {
  const { t } = useI18n()
  const confirm = useConfirm()
  const set = useAction((change: Partial<Pin>) => api.post(`/gpio/${pin.gpio}`, change), { refresh: [['gpio']] })
  const toOutput = async () => {
    if (await confirm({ title: t('gpio_confirm_title', { n: pin.gpio }), body: t('gpio_confirm_body'), action: t('continue') })) set.mutate({ mode: 'output', level: 'low' })
  }
  const mode = pin.mode === 'input' || pin.mode === 'output' ? pin.mode : ''
  return (
    <div className="space-y-5 p-4">
      <div>
        <h2 className="text-base font-semibold">GPIO{pin.gpio}</h2>
        <p className="mt-0.5 text-muted">{t('gpio_physical', { n: physical })} · {pin.mode === 'alt' ? `${t('gpio_alt')}: ${pin.function}` : t(modeKey[pin.mode])}</p>
      </div>
      <div>
        <p className="mb-1.5 font-medium">{t('gpio_mode')}</p>
        <Segmented label={t('gpio_mode')} value={mode} onChange={(m) => (m === 'output' ? void toOutput() : set.mutate({ mode: 'input', pull: pin.pull }))} options={[{ value: 'input', label: t('gpio_input') }, { value: 'output', label: t('gpio_output') }]} />
      </div>
      {pin.level && pin.mode !== 'output' && <p><span className="font-medium">{t('gpio_level')}:</span> {t(pin.level === 'high' ? 'gpio_high' : 'gpio_low')}</p>}
      {pin.mode === 'output' && (
        <div>
          <p className="mb-1.5 font-medium">{t('gpio_level')}</p>
          <Segmented label={t('gpio_level')} value={pin.level} onChange={(level) => set.mutate({ mode: 'output', level })} options={[{ value: 'low', label: t('gpio_low') }, { value: 'high', label: t('gpio_high') }]} />
        </div>
      )}
      {pin.mode === 'input' && (
        <div>
          <p className="mb-1.5 font-medium">{t('gpio_pull')}</p>
          <Segmented label={t('gpio_pull')} value={pin.pull} onChange={(pull) => set.mutate({ mode: 'input', pull })} options={[{ value: 'none', label: t('gpio_pull_none') }, { value: 'up', label: t('gpio_pull_up') }, { value: 'down', label: t('gpio_pull_down') }]} />
        </div>
      )}
    </div>
  )
}
