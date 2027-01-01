import type { ComponentProps, ReactNode } from 'react';
import { InputGroup, InputGroupInput, InputGroupTextarea } from '@/components/ui/input-group';

type PromptProps = { icon?: ReactNode; action?: ReactNode } & (({ rows?: never } & ComponentProps<'input'>) | ({ rows: number } & ComponentProps<'textarea'>));

export function PromptField({ icon, action, ...props }: PromptProps) {
  const control = 'h-auto min-h-0 min-w-0 px-0 py-3 leading-[22px] sm:text-[15px] md:text-[15px]';
  return (
    <InputGroup className="h-auto gap-3 rounded-xl border-primary-border bg-card pr-2 pl-4 shadow-none has-[[data-slot=input-group-control]:focus-visible]:ring-1 dark:bg-card">
      {icon}
      {props.rows !== undefined ? <InputGroupTextarea {...props} className={`${control} max-h-32`} /> : <InputGroupInput {...props} className={control} />}
      {action && <div className="shrink-0 self-end pb-[7px]">{action}</div>}
    </InputGroup>
  );
}
