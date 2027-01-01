import { CheckCircle2, ChevronsUpDown, Loader2, Plug, Settings2, Sparkles } from 'lucide-react';
import { useEffect, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { HttpError } from 'universal-client';
import { type AskSettings, askMelodyClient } from '@/clients/ask-melody.client';
import { NewBadge, useNewFeature } from '@/components/atoms/new-feature';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Command, CommandEmpty, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { FormSheet } from '@/components/ui/form-sheet';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Switch } from '@/components/ui/switch';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { canConnectOpenRouter, openRouterURL, startOpenRouter } from './openrouter';

export function AskSettingsButton({ trigger = false }: { trigger?: boolean }) {
  const { t } = useTranslation();
  const [loading, setLoading] = useState(false);
  const [settings, setSettings] = useState<AskSettings>();
  const [redirect, setRedirect] = useState<string>();
  useEffect(() => {
    if (!settings && redirect) {
      setRedirect(undefined);
      window.location.assign(redirect);
    }
  }, [redirect, settings]);
  const { isNew } = useNewFeature('askMelodySettings', !!settings);
  const label = t('AskMelody.setup');

  async function open() {
    setLoading(true);
    try {
      setSettings(await askMelodyClient.settings());
    } catch {
      toast.error(t('AdminSettings.unavailable'));
    } finally {
      setLoading(false);
    }
  }

  return (
    <>
      <Button
        variant="outline"
        size={trigger ? 'icon' : 'sm'}
        className={trigger ? 'relative border-primary/30 bg-primary/10 text-primary hover:bg-primary/20 dark:bg-primary/10 dark:hover:bg-primary/20' : undefined}
        onClick={open}
        disabled={loading}
        title={label}
        aria-label={label}
        aria-description={trigger && isNew ? t('common.new') : undefined}
      >
        {loading ? <Loader2 className="animate-spin" /> : trigger ? <Sparkles /> : <Settings2 />}
        {trigger && isNew && <NewBadge dot />}
        {!trigger && label}
      </Button>
      {settings && <SettingsForm saved={settings} onRedirect={setRedirect} onClose={() => setSettings(undefined)} />}
    </>
  );
}

function SettingsForm({ saved, onRedirect, onClose }: { saved: AskSettings; onRedirect: (url: string) => void; onClose: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const [enabled, setEnabled] = useState(true);
  const connected = saved.baseUrl === openRouterURL && saved.hasKey;
  const [openRouter, setOpenRouter] = useState(connected);
  const [address, setAddress] = useState(connected ? '' : saved.baseUrl);
  const [model, setModel] = useState(saved.model);
  const [key, setKey] = useState('');
  const [clearKey, setClearKey] = useState(false);
  const [test, setTest] = useState<'pending' | 'success' | 'invalid' | 'failed'>();
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  const baseUrl = openRouter ? openRouterURL : address.trim().replace(/\/+$/, '');
  const sameEndpoint = baseUrl === saved.baseUrl;
  const connecting = enabled && openRouter && !connected;
  const dirty = !connecting && (!enabled || !sameEndpoint || model.trim() !== saved.model || !!key || clearKey);

  const apiKey = clearKey ? '' : key.trim() || undefined;
  const connection = { enabled: true as const, baseUrl, model: model.trim(), apiKey };
  const valid = !!baseUrl && !!connection.model;
  const testing = test === 'pending';

  function resetTest() {
    request.current?.abort();
    setTest(undefined);
  }

  function chooseModel(value: string) {
    resetTest();
    setModel(value);
  }

  async function testConnection() {
    const controller = new AbortController();
    request.current = controller;
    setTest('pending');
    try {
      await askMelodyClient.testConnection(connection, controller.signal);
      if (!controller.signal.aborted) {
        setTest('success');
      }
    } catch (error) {
      if (!controller.signal.aborted) {
        setTest(error instanceof HttpError && error.status === 400 ? 'invalid' : 'failed');
      }
    }
  }

  async function save() {
    if (connecting) {
      try {
        onRedirect(await startOpenRouter());
      } catch {
        throw new Error(t('AskMelody.openRouterFailed'));
      }
      return;
    }
    try {
      await askMelodyClient.updateSettings(enabled ? connection : { enabled: false });
    } catch (error) {
      throw new Error(t(error instanceof HttpError && error.status === 400 ? 'AskMelody.invalidSettings' : 'AdminSettings.saveError'));
    }
    toast.success(t('AdminSettings.saved'));
    window.dispatchEvent(new Event('ask-melody-settings'));
  }

  return (
    <FormSheet
      title={t('AskMelody.setup')}
      description={t('AskMelody.setupDescription')}
      dirty={dirty}
      allowPristine={connecting}
      valid={connecting ? canConnectOpenRouter : !enabled || (valid && !testing)}
      submitLabel={connecting ? t('AskMelody.connectOpenRouter') : undefined}
      savingLabel={connecting ? t('AskMelody.connecting') : undefined}
      onSubmit={save}
      onClose={onClose}
    >
      {saved.baseUrl && (
        <div className="flex items-center justify-between gap-3">
          <Label htmlFor={`${id}-enabled`}>{t('AskMelody.available')}</Label>
          <Switch
            id={`${id}-enabled`}
            checked={enabled}
            onCheckedChange={(value) => {
              resetTest();
              setEnabled(value);
            }}
          />
        </div>
      )}
      {enabled && (
        <Tabs
          value={openRouter ? 'openrouter' : 'custom'}
          onValueChange={(value) => {
            resetTest();
            const next = value === 'openrouter';
            setOpenRouter(next);
            setKey('');
            setClearKey(false);
            setModel(next === connected ? saved.model : '');
          }}
        >
          <TabsList className="w-full" aria-label={t('AskMelody.provider')}>
            <TabsTrigger value="custom">{t('AskMelody.custom')}</TabsTrigger>
            <TabsTrigger value="openrouter">OpenRouter</TabsTrigger>
          </TabsList>
        </Tabs>
      )}
      {!enabled ? (
        <p className="text-sm text-destructive">{t('AskMelody.removeWarning')}</p>
      ) : openRouter ? (
        <div className="space-y-2 text-sm">
          <p>{t(connected ? 'AskMelody.connected' : 'AskMelody.openRouterIntro')}</p>
          <p className="text-muted-foreground">{t('AskMelody.billing')}</p>
          {connecting && !canConnectOpenRouter && <p className="text-destructive">{t('AskMelody.webOnly')}</p>}
        </div>
      ) : (
        <>
          <div className="space-y-2">
            <Label htmlFor={`${id}-url`}>{t('AskMelody.baseUrl')}</Label>
            <Input
              id={`${id}-url`}
              type="url"
              required
              value={address}
              onChange={(event) => {
                resetTest();
                setAddress(event.target.value);
                setKey('');
                setClearKey(false);
              }}
              placeholder="https://api.openai.com/v1"
              spellCheck={false}
              autoComplete="off"
            />
            <p className="text-xs leading-relaxed text-muted-foreground">{t('AskMelody.baseUrlHint')}</p>
          </div>
          <div className="space-y-2">
            <Label htmlFor={`${id}-key`}>{t('AskMelody.apiKey')}</Label>
            <Input
              id={`${id}-key`}
              type="password"
              autoComplete="new-password"
              value={key}
              disabled={clearKey}
              placeholder={saved.hasKey && sameEndpoint && !clearKey ? t('AskMelody.keepKey') : undefined}
              onChange={(event) => {
                resetTest();
                setKey(event.target.value);
              }}
            />
            {saved.hasKey &&
              (sameEndpoint ? (
                <Label className="flex items-center gap-2 pt-1 text-xs">
                  <Checkbox
                    checked={clearKey}
                    onCheckedChange={(value) => {
                      resetTest();
                      setClearKey(value === true);
                      setKey('');
                    }}
                  />
                  {t('AskMelody.clearKey')}
                </Label>
              ) : (
                <p className="text-xs text-muted-foreground">{t('AskMelody.newEndpoint')}</p>
              ))}
          </div>
        </>
      )}
      {enabled && !connecting && (
        <>
          <div className="space-y-2">
            <Label htmlFor={`${id}-model`}>{t('AskMelody.model')}</Label>
            <div className="flex items-center gap-2">
              <Input id={`${id}-model`} required value={model} onChange={(event) => chooseModel(event.target.value)} placeholder="qwen3:8b" spellCheck={false} autoComplete="off" />
              <ModelPicker baseUrl={baseUrl} apiKey={apiKey} onPick={chooseModel} />
            </div>
          </div>
          <div className="space-y-2">
            <Button variant="outline" size="sm" onClick={testConnection} disabled={!valid || testing}>
              {testing ? <Loader2 className="animate-spin" /> : <Plug />}
              {t(testing ? 'AskMelody.testing' : 'AskMelody.test')}
            </Button>
            <div aria-live="polite" className="text-xs leading-relaxed">
              {!test && <p className="text-muted-foreground">{t('AskMelody.testHint')}</p>}
              {test === 'success' && (
                <p className="flex items-center gap-1.5">
                  <CheckCircle2 className="size-4 text-primary" /> {t('AskMelody.testSuccess')}
                </p>
              )}
              {(test === 'invalid' || test === 'failed') && (
                <p role="alert" className="text-destructive">
                  {t(test === 'invalid' ? 'AskMelody.invalidSettings' : 'AskMelody.testFailed')}
                </p>
              )}
            </div>
          </div>
        </>
      )}
    </FormSheet>
  );
}

function ModelPicker({ baseUrl, apiKey, onPick }: { baseUrl: string; apiKey?: string; onPick: (model: string) => void }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [models, setModels] = useState<string[] | 'error'>();
  useEffect(() => {
    if (!open) {
      return;
    }
    const controller = new AbortController();
    askMelodyClient.listModels({ enabled: true, baseUrl, apiKey }, controller.signal).then(
      (result) => {
        if (!controller.signal.aborted) {
          setModels(result.models);
        }
      },
      () => {
        if (!controller.signal.aborted) {
          setModels('error');
        }
      },
    );
    return () => controller.abort();
  }, [open, baseUrl, apiKey]);

  return (
    <Popover
      modal
      open={open}
      onOpenChange={(value) => {
        setOpen(value);
        setModels(undefined);
      }}
    >
      <PopoverTrigger asChild>
        <Button variant="outline" disabled={!baseUrl}>
          <ChevronsUpDown /> {t('AskMelody.browse')}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-[min(22rem,90vw)] p-0">
        {!models ? (
          <p role="status" className="flex items-center gap-2 p-3 text-sm">
            <Loader2 className="size-4 animate-spin" />
            {t('AskMelody.loadingModels')}
          </p>
        ) : models === 'error' || models.length === 0 ? (
          <p role="status" className="p-3 text-sm text-muted-foreground">
            {t(models === 'error' ? 'AskMelody.modelsFailed' : 'AskMelody.noModels')}
          </p>
        ) : (
          <Command>
            <CommandInput placeholder={t('Editor.search')} />
            <CommandList className="max-h-56">
              <CommandEmpty>{t('Editor.noMatch')}</CommandEmpty>
              {models.map((model) => (
                <CommandItem
                  key={model}
                  value={model}
                  className="wrap-anywhere"
                  onSelect={() => {
                    onPick(model);
                    setOpen(false);
                  }}
                >
                  {model}
                </CommandItem>
              ))}
            </CommandList>
          </Command>
        )}
      </PopoverContent>
    </Popover>
  );
}
