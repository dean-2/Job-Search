import type { FormEvent } from 'react'
import type { RecordFields } from './api'
import type { Field } from './fields'

interface Props {
  title: string
  fields: Field[]
  values?: RecordFields
  busy: boolean
  onSave: (values: RecordFields, form: HTMLFormElement) => void
  onRemove?: () => void
}

export function Editor({ title, fields, values, busy, onSave, onRemove }: Props) {
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = event.currentTarget
    const inputs = new FormData(form)
    const data: RecordFields = {}
    for (const [key, , kind] of fields) {
      const value = String(inputs.get(key) ?? '')
      switch (kind) {
        case 'lines': data[key] = value.split('\n').map((line) => line.trim()).filter(Boolean); break
        case 'flag': data[key] = inputs.has(key); break
        case 'number': data[key] = Number(value); break
        case 'date': data[key] = value || null; break
        default: data[key] = value
      }
    }
    onSave(data, form)
  }

  return (
    <details className="record-editor" open={title === 'Profile details' || undefined}>
      <summary>{title}</summary>
      <form onSubmit={submit}>
        <fieldset disabled={busy}>
          {fields.map(([key, label, kind]) => {
            const value = values?.[key]
            const text = Array.isArray(value) ? value.join('\n') : String(value ?? '')
            return (
              <label key={key}>
                {label}
                {kind === 'lines' || kind === 'paragraph'
                  ? <textarea name={key} defaultValue={text} />
                  : kind === 'flag'
                    ? <input type="checkbox" name={key} defaultChecked={value === true} />
                    : <input name={key} type={kind ?? 'text'} min={kind === 'number' ? 0 : undefined}
                        defaultValue={kind === 'date' ? text.slice(0, 10) : text} />}
              </label>
            )
          })}
          <div className="editor-actions">
            <button type="submit">{values ? 'Save draft' : 'Add'}</button>
            {onRemove && <button type="button" className="secondary" onClick={onRemove}>Remove</button>}
          </div>
        </fieldset>
      </form>
    </details>
  )
}
