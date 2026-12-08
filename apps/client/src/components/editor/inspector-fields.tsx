import { RotateCcw } from 'lucide-react';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
import type { FieldState } from './use-draft';

interface FieldProps {
  label: string;
  htmlFor?: string;
  dirty: boolean;
  onReset: () => void;
  onClear?: () => void;
  hint?: string;
  children: ReactNode;
}

export function Field({ label, htmlFor, dirty, onReset, onClear, hint, children }: FieldProps) {
  const { t } = useTranslation();
  return (
    <div className="space-y-2" data-dirty={dirty || undefined}>
      <div className="flex min-h-6 items-center gap-2">
        <Label htmlFor={htmlFor}>{label}</Label>
        {dirty && <span role="img" aria-label={t('Editor.changed')} className="size-1.5 rounded-full bg-primary" />}
        <span className="ml-auto flex items-center gap-1">
          {onClear && (
            <Button type="button" variant="ghost" size="xs" aria-label={t('Editor.clearField', { field: label })} onClick={onClear}>
              {t('Editor.clear')}
            </Button>
          )}
          {dirty && (
            <Button type="button" variant="ghost" size="xs" aria-label={t('Editor.resetField', { field: label })} onClick={onReset}>
              <RotateCcw />
              {t('Editor.reset')}
            </Button>
          )}
        </span>
      </div>
      {children}
      {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
    </div>
  );
}

interface TextProps {
  id: string;
  state: FieldState<string>;
  onChange: (value: string) => void;
  invalid?: boolean;
}

export function TextInput({ id, state, onChange, invalid }: TextProps) {
  const { t } = useTranslation();
  return <Input id={id} value={state.value ?? ''} placeholder={state.mixed ? t('Editor.multipleValues') : undefined} aria-invalid={invalid || undefined} onChange={(event) => onChange(event.target.value)} />;
}

export function TextAreaInput({ id, state, onChange }: Omit<TextProps, 'invalid'>) {
  const { t } = useTranslation();
  return <Textarea id={id} rows={4} value={state.value ?? ''} placeholder={state.mixed ? t('Editor.multipleValues') : undefined} onChange={(event) => onChange(event.target.value)} />;
}

interface NumberProps {
  id: string;
  state: FieldState<number | null>;
  onChange: (value: number | null) => void;
}

export function NumberInput({ id, state, onChange }: NumberProps) {
  const { t } = useTranslation();
  return (
    <Input
      id={id}
      type="number"
      inputMode="numeric"
      min={0}
      value={state.value ?? ''}
      placeholder={state.mixed ? t('Editor.multipleValues') : undefined}
      onChange={(event) => {
        const raw = event.target.value;
        const parsed = Number(raw);
        if (raw === '') {
          onChange(null);
        } else if (Number.isInteger(parsed) && parsed >= 0) {
          onChange(parsed);
        }
      }}
    />
  );
}
