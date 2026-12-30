import type { ReactNode } from 'react';
import { type SelectionKind, SelectionScope } from '@/components/editor/selection';
import { useCardHeight } from '@/hooks/use-card-height';
import { cn } from '@/lib/utils';

interface Props<T> {
  items: readonly T[];
  getKey: (item: T) => string;
  children: (item: T) => ReactNode;
  fallbackHeight: number;
  trailing?: ReactNode;
  selectKind?: SelectionKind;
}

export function CardGrid<T>({ items, getKey, children, fallbackHeight, trailing, selectKind }: Props<T>) {
  const [cardHeight, measureCard] = useCardHeight(fallbackHeight);
  const reserve = { containIntrinsicSize: `auto ${cardHeight}px` };

  const grid = (
    <div className={cn('media-grid', selectKind === 'artist' && 'media-grid-artists')}>
      {items.map((item, index) => (
        <div key={getKey(item)} ref={index === 0 ? measureCard : undefined} className="offscreen-skip" style={reserve}>
          {children(item)}
        </div>
      ))}
      {trailing && (
        <div className="offscreen-skip" style={reserve}>
          {trailing}
        </div>
      )}
    </div>
  );

  return selectKind ? (
    <SelectionScope kind={selectKind} order={items.map(getKey)}>
      {grid}
    </SelectionScope>
  ) : (
    grid
  );
}
