import { CheckCircle2, ChevronDown, Ellipsis, Loader2, Plug, Power, Server, Settings2, Sparkles, Trash2, Waypoints } from 'lucide-react';
import { useCallback, useEffect, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { HttpError } from 'universal-client';
import { type AskSettings, askMelodyClient } from '@/clients/ask-melody.client';
import { NewBadge, useNewFeature } from '@/components/atoms/new-feature';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { FormSheet } from '@/components/ui/form-sheet';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { ModelCombobox } from './model-combobox';
import { canConnectOpenRouter, openRouterURL, startOpenRouter } from './openrouter';

type Service = 'custom' | 'openrouter';

function currentService(saved: AskSettings) {
  return saved.baseUrl === openRouterURL && saved.hasKey ? 'openrouter' : saved.baseUrl ? 'custom' : null;
}

export function AskSettingsButton({ trigger = false, onOpenChange }: { trigger?: boolean; onOpenChange?: (open: boolean) => void }) {
  const { t } = useTranslation();
  const [menu, setMenu] = useState(false);
  const [settings, setSettings] = useState<AskSettings | null>();
  const [service, setService] = useState<Service>();
  const { isNew } = useNewFeature('askMelodySettings', menu || !!service);
  const label = t('AskMelody.setup');
  const current = settings && currentService(settings);
  const provider = current === 'openrouter' ? 'OpenRouter' : t('AskMelody.custom');
  const model = current === 'openrouter' && settings?.model === 'openrouter/auto' ? t('AskMelody.auto') : settings?.model;
  const loadSettings = !service && (!trigger || menu);
  const request = useRef<AbortController | null>(null);

  const refresh = useCallback(() => {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    askMelodyClient.settings(controller.signal).then(
      (saved) => {
        if (!controller.signal.aborted) {
          setSettings(saved);
        }
      },
      () => {
        if (!controller.signal.aborted) {
          setMenu(false);
          setSettings(null);
          if (trigger) {
            toast.error(t('AdminSettings.unavailable'));
          }
        }
      },
    );
  }, [t, trigger]);

  useEffect(() => {
    if (!loadSettings) {
      return;
    }
    refresh();
    window.addEventListener('focus', refresh);
    window.addEventListener('ask-melody-settings', refresh);
    return () => {
      request.current?.abort();
      window.removeEventListener('focus', refresh);
      window.removeEventListener('ask-melody-settings', refresh);
    };
  }, [loadSettings, refresh]);

  function open(id: Service) {
    setService(id);
    onOpenChange?.(true);
  }

  const setup = (
    <DropdownMenu
      open={menu}
      onOpenChange={(next) => {
        if (trigger && next) {
          setSettings(undefined);
        }
        setMenu(next);
      }}
    >
      <DropdownMenuTrigger asChild>
        {trigger ? (
          <Button variant="outline" size="icon" className="relative border-primary/30 bg-primary/10 text-primary hover:bg-primary/20 dark:bg-primary/10 dark:hover:bg-primary/20" title={label} aria-label={label} aria-description={isNew ? t('common.new') : undefined}>
            <Sparkles />
            {isNew && <NewBadge dot />}
          </Button>
        ) : (
          <Button variant="outline" size="sm" aria-label={label}>
            <Settings2 />
            {t('ProviderCardActions.configure')}
            <ChevronDown />
          </Button>
        )}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="grid w-60 auto-rows-fr">
        <DropdownMenuItem disabled={!settings} className="gap-3 px-3 py-2.5" onSelect={() => open('custom')}>
          <Server />
          {t('AskMelody.custom')}
        </DropdownMenuItem>
        <DropdownMenuItem disabled={!settings} className="gap-3 px-3 py-2.5" onSelect={() => open('openrouter')}>
          <Waypoints />
          OpenRouter
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );

  return (
    <>
      {trigger ? (
        setup
      ) : (
        <div className="@container flex flex-wrap items-center justify-between gap-4 rounded-xl border bg-card p-4">
          <div className="min-w-0 flex-1 basis-52">
            <div className="flex flex-wrap items-center gap-2 text-sm font-medium">
              Ask Melody
              {settings && current && (
                <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
                  <span className={settings.enabled ? 'size-2 rounded-full bg-emerald-500' : 'size-2 rounded-full bg-muted-foreground'} />
                  {t(settings.enabled ? 'AskMelody.active' : 'AskMelody.inactive')}
                </span>
              )}
              {isNew && <NewBadge />}
            </div>
            {settings === null ? (
              <p role="alert" className="mt-0.5 text-sm text-destructive">
                {t('AdminSettings.unavailable')}
              </p>
            ) : (
              <p className="mt-0.5 wrap-anywhere text-[12.5px] text-muted-foreground">{current ? `${provider} · ${model}` : t('AskMelody.setupDescription')}</p>
            )}
          </div>
          {settings === null && (
            <Button variant="outline" size="sm" onClick={refresh}>
              {t('AskMelody.retry')}
            </Button>
          )}
          {settings && (current ? <ServiceActions enabled={settings.enabled} onEdit={() => open(current)} /> : setup)}
        </div>
      )}
      {settings && service && (
        <SettingsForm
          service={service}
          onServiceChange={setService}
          saved={settings}
          onConnected={setSettings}
          onClose={() => {
            setService(undefined);
            onOpenChange?.(false);
          }}
        />
      )}
    </>
  );
}

function ServiceActions({ enabled, onEdit }: { enabled: boolean; onEdit: () => void }) {
  const { t } = useTranslation();
  const [action, setAction] = useState<'pause' | 'resume' | 'delete'>();
  const removing = action === 'delete';
  const pausing = action === 'pause';
  const toggleLabel = t(enabled ? 'AskMelody.pauseService' : 'AskMelody.resumeService');
  const toggle = () => setAction(enabled ? 'pause' : 'resume');
  const remove = () => setAction('delete');

  return (
    <div className="flex items-center gap-2">
      <Button variant="outline" size="sm" aria-label={t('AskMelody.edit')} onClick={onEdit}>
        <Settings2 />
        {t('ProviderCardActions.edit')}
      </Button>
      <div className="hidden items-center gap-2 @3xl:flex">
        <Button variant="outline" size="sm" aria-label={toggleLabel} onClick={toggle}>
          <Power />
          {t(enabled ? 'AskMelody.pauseShort' : 'AskMelody.resumeShort')}
        </Button>
        <Button variant="ghost" size="sm" className="text-destructive hover:bg-destructive/10 hover:text-destructive" aria-label={t('AskMelody.remove')} onClick={remove}>
          <Trash2 />
          {t('ProviderCardActions.delete')}
        </Button>
      </div>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" size="icon-sm" className="@3xl:hidden" aria-label={t('AskMelody.actions')}>
            <Ellipsis />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onSelect={toggle}>
            <Power />
            {toggleLabel}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" onSelect={remove}>
            <Trash2 />
            {t('AskMelody.remove')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {action && (
        <ConfirmDialog
          title={t(removing ? 'AskMelody.removeTitle' : pausing ? 'AskMelody.pauseTitle' : 'AskMelody.resumeTitle')}
          description={t(removing ? 'AskMelody.removeWarning' : pausing ? 'AskMelody.pauseHint' : 'AskMelody.resumeHint')}
          label={t(removing ? 'ProviderCardActions.delete' : pausing ? 'AskMelody.pauseService' : 'AskMelody.resumeService')}
          errorMessage={t('AdminSettings.saveError')}
          destructive={removing}
          onClose={() => setAction(undefined)}
          onConfirm={async () => {
            if (removing) {
              await askMelodyClient.deleteSettings();
            } else {
              await askMelodyClient.updateSettings({ enabled: !pausing });
            }
            window.dispatchEvent(new Event('ask-melody-settings'));
          }}
        />
      )}
    </div>
  );
}

interface SettingsFormProps {
  service: Service;
  onServiceChange: (service: Service) => void;
  saved: AskSettings;
  onConnected: (settings: AskSettings) => void;
  onClose: () => void;
}

function SettingsForm({ service, onServiceChange, saved, onConnected, onClose }: SettingsFormProps) {
  const { t } = useTranslation();
  const id = useId();
  const current = currentService(saved);
  const openRouter = service === 'openrouter';
  const [address, setAddress] = useState(current === 'custom' ? saved.baseUrl : '');
  const [customModel, setCustomModel] = useState(current === 'custom' ? saved.model : '');
  const [routerModel, setRouterModel] = useState(current === 'openrouter' ? saved.model : '');
  const model = openRouter ? routerModel : customModel;
  const [key, setKey] = useState('');
  const [clearKey, setClearKey] = useState(false);
  const [test, setTest] = useState<'pending' | 'native' | 'compatible' | 'invalid' | 'busy' | 'failed'>();
  const [authorization, setAuthorization] = useState<'pending' | 'saving' | 'failed' | 'blocked'>();
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  const customUrl = address.trim().replace(/\/+$/, '');
  const baseUrl = openRouter ? openRouterURL : customUrl;
  const sameEndpoint = current === 'custom' && customUrl === saved.baseUrl;
  const connecting = openRouter && current !== 'openrouter';
  const tested = test === 'native' || test === 'compatible';
  const needsTest = !!current && !openRouter && !sameEndpoint && !tested;
  const customChanged = !!key.trim() || clearKey || (current === 'custom' ? !sameEndpoint || customModel.trim() !== saved.model : !!customUrl || !!customModel);
  const routerChanged = current === 'openrouter' && routerModel.trim() !== saved.model;
  const capabilitiesChanged = tested && (saved.nativeTools ?? true) !== (test === 'native');

  const apiKey = openRouter ? undefined : clearKey ? '' : key.trim() || undefined;
  const connection = { enabled: true as const, baseUrl, model: model.trim(), apiKey };
  const valid = !!baseUrl && !!connection.model;
  const testing = test === 'pending';

  function resetTest() {
    request.current?.abort();
    setTest(undefined);
    setAuthorization(undefined);
  }

  function chooseModel(value: string) {
    resetTest();
    if (openRouter) {
      setRouterModel(value);
    } else {
      setCustomModel(value);
    }
  }

  async function testConnection() {
    const controller = new AbortController();
    request.current = controller;
    setTest('pending');
    try {
      const { nativeTools } = await askMelodyClient.testConnection(connection, controller.signal);
      if (!controller.signal.aborted) {
        setTest(nativeTools ? 'native' : 'compatible');
      }
    } catch (error) {
      if (!controller.signal.aborted) {
        const status = error instanceof HttpError ? error.status : undefined;
        setTest(status === 400 ? 'invalid' : status === 429 ? 'busy' : 'failed');
      }
    }
  }

  async function connect() {
    request.current?.abort();
    const popup = window.open('about:blank', '_blank', 'popup,width=600,height=760');
    if (!popup) {
      setAuthorization('blocked');
      return;
    }
    const controller = new AbortController();
    request.current = controller;
    setAuthorization('pending');
    try {
      const settings = await startOpenRouter(popup, controller.signal, () => setAuthorization('saving'));
      window.dispatchEvent(new Event('ask-melody-settings'));
      if (!controller.signal.aborted) {
        setAuthorization(undefined);
        setAddress('');
        setCustomModel('');
        setKey('');
        setClearKey(false);
        setRouterModel(settings.model);
        onConnected(settings);
      }
    } catch {
      if (!controller.signal.aborted) {
        setAuthorization('failed');
      }
    }
  }

  async function save() {
    try {
      await askMelodyClient.updateSettings({ ...connection, nativeTools: tested ? test === 'native' : undefined, enabled: !saved.baseUrl || saved.enabled });
    } catch (error) {
      throw new Error(t(error instanceof HttpError && error.status === 400 ? 'AskMelody.invalidSettings' : 'AdminSettings.saveError'));
    }
    toast.success(t('AdminSettings.saved'));
    window.dispatchEvent(new Event('ask-melody-settings'));
  }

  return (
    <FormSheet
      title={t('AskMelody.setup')}
      description={current ? undefined : openRouter ? 'OpenRouter' : t('AskMelody.customHint')}
      dirty={customChanged || routerChanged || capabilitiesChanged}
      valid={valid && !testing && !needsTest && (capabilitiesChanged || (openRouter ? routerChanged : customChanged))}
      submitAction={
        connecting ? (
          <Button type="button" onClick={connect} disabled={!canConnectOpenRouter || authorization === 'saving'}>
            {t(authorization === 'pending' ? 'AskMelody.restartConnection' : authorization === 'saving' ? 'Editor.saving' : 'AskMelody.connectOpenRouter')}
          </Button>
        ) : undefined
      }
      onSubmit={save}
      onClose={onClose}
    >
      {current && (
        <div className="space-y-2">
          <Label htmlFor={`${id}-service`}>{t('AskMelody.service')}</Label>
          <Select
            value={service}
            onValueChange={(value: Service) => {
              resetTest();
              onServiceChange(value);
            }}
          >
            <SelectTrigger id={`${id}-service`} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="custom">
                <Server />
                {t('AskMelody.custom')}
              </SelectItem>
              <SelectItem value="openrouter">
                <Waypoints />
                OpenRouter
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
      )}
      {saved.baseUrl && !saved.enabled && <p className="text-sm text-muted-foreground">{t('AskMelody.pausedHint')}</p>}
      {openRouter ? (
        <div className="space-y-2 text-sm">
          <p>{t(connecting ? 'AskMelody.openRouterIntro' : 'AskMelody.connected')}</p>
          <p className="text-muted-foreground">{t('AskMelody.billing')}</p>
          {connecting && !canConnectOpenRouter && <p className="text-destructive">{t('AskMelody.webOnly')}</p>}
          {authorization === 'pending' && (
            <p role="status" className="flex items-center gap-2">
              <Loader2 className="size-4 shrink-0 animate-spin" />
              {t('AskMelody.openRouterPending')}
            </p>
          )}
          {(authorization === 'failed' || authorization === 'blocked') && (
            <p role="alert" className="text-destructive">
              {t(authorization === 'blocked' ? 'AskMelody.openRouterBlocked' : 'AskMelody.openRouterFailed')}
            </p>
          )}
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
      {!connecting && (
        <>
          <div className="space-y-2">
            <Label htmlFor={`${id}-model`}>{t('AskMelody.model')}</Label>
            <ModelCombobox key={service} id={`${id}-model`} value={model} onChange={chooseModel} baseUrl={baseUrl} apiKey={apiKey} />
          </div>
          <div className="space-y-2">
            <Button variant="outline" size="sm" onClick={testConnection} disabled={!valid || testing}>
              {testing ? <Loader2 className="animate-spin" /> : <Plug />}
              {t(testing ? 'AskMelody.testing' : 'AskMelody.test')}
            </Button>
            <div aria-live="polite" className="text-xs leading-relaxed">
              {!test && <p className="text-muted-foreground">{t(needsTest ? 'AskMelody.replaceHint' : 'AskMelody.testHint')}</p>}
              {tested && (
                <p className="flex items-center gap-1.5">
                  <CheckCircle2 className="size-4 shrink-0 text-primary" /> {t(test === 'native' ? 'AskMelody.testNative' : 'AskMelody.testCompatible')}
                </p>
              )}
              {(test === 'invalid' || test === 'busy' || test === 'failed') && (
                <p role="alert" className="text-destructive">
                  {t(test === 'invalid' ? 'AskMelody.invalidSettings' : test === 'busy' ? 'AskMelody.busy' : 'AskMelody.testFailed')}
                </p>
              )}
            </div>
          </div>
        </>
      )}
    </FormSheet>
  );
}
