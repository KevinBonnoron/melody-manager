import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { useTheme } from '@/providers/ThemeProvider';

const locales = { dmy: 'en-GB', mdy: 'en-US', iso: 'sv-SE' };

export function useDateFormatter() {
  const {
    i18n: { language },
  } = useTranslation();
  const { dateFormat } = useTheme();
  return useMemo(() => {
    const calendar = new Intl.DateTimeFormat(dateFormat === 'auto' ? language : locales[dateFormat], { year: 'numeric', month: dateFormat === 'auto' ? 'short' : '2-digit', day: '2-digit' });
    const clock = new Intl.DateTimeFormat(language, { hour: '2-digit', minute: '2-digit' });
    return (value: string, withTime = false) => {
      const date = new Date(value.replace(' ', 'T'));
      if (Number.isNaN(date.getTime())) {
        return undefined;
      }
      return withTime ? `${calendar.format(date)} · ${clock.format(date)}` : calendar.format(date);
    };
  }, [dateFormat, language]);
}
