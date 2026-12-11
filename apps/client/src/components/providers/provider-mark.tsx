import { Music2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { usePlugins } from '@/hooks/use-plugins';
import { getSourceColor } from '@/lib/source-colors';
import { cn } from '@/lib/utils';
import { getProviderInfoFromManifests, type ProviderIcon } from './provider-info';

const SIZES = {
  xs: 'size-[18px] rounded-[6px] [&>svg]:size-2.5',
  sm: 'size-6 rounded-[7px] [&>svg]:size-3.5',
  md: 'size-8 rounded-[10px] [&>svg]:size-4',
  lg: 'size-[38px] rounded-[10px] [&>svg]:size-[18px]',
  xl: 'size-12 rounded-xl [&>svg]:size-6',
};

interface Props {
  provider: string;
  size?: keyof typeof SIZES;
  /** Overrides the manifest icon, for callers with their own fallback. */
  icon?: ProviderIcon;
  /** Makes the mark an image with this accessible name and tooltip; decorative otherwise. */
  label?: string;
  className?: string;
}

/** The provider's brand glyph in white on a tile of its colour. Brand glyphs have holes, so they only read correctly on their own colour. */
export function ProviderMark({ provider, size = 'sm', icon, label, className }: Props) {
  const { t } = useTranslation();
  const { manifests } = usePlugins();
  const Icon = icon ?? getProviderInfoFromManifests(t, manifests)[provider]?.icon ?? Music2;
  const markClassName = cn('grid shrink-0 place-items-center text-white shadow-[inset_0_0_0_1px_rgba(0,0,0,0.3),0_1px_2px_rgba(0,0,0,0.3)]', SIZES[size], className);
  const style = { backgroundColor: getSourceColor(provider) };
  if (label) {
    return (
      <span role="img" aria-label={label} title={label} className={markClassName} style={style}>
        <Icon />
      </span>
    );
  }

  return (
    <span aria-hidden="true" className={markClassName} style={style}>
      <Icon />
    </span>
  );
}
