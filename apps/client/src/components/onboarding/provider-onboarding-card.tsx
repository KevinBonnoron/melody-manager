import { eq, useLiveQuery } from '@tanstack/react-db';
import { CheckCircle2, Circle, Link, Lock, Plus, Settings, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { connectionCollection } from '@/collections/connection.collection';
import { providerCollection } from '@/collections/provider.collection';
import { providerConfigCollection } from '@/collections/provider-config.collection';
import { useAuthUser } from '@/hooks/use-auth-user';
import { usePlugins } from '@/hooks/use-plugins';
import type { PluginManifest, ProviderConfig } from '@/shared';
import { saveProviderConfig } from '../providers/provider-config';
import { ProviderConfigSheet, ProviderConnectionSheet } from '../providers/provider-form-sheet';
import { getProviderInfoFromManifests } from '../providers/provider-info';
import { ProviderMark } from '../providers/provider-mark';
import { Button } from '../ui/button';
import { Card, CardAction, CardFooter, CardHeader, CardTitle } from '../ui/card';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '../ui/dialog';

interface Props {
  manifest: PluginManifest;
}

export function ProviderOnboardingCard({ manifest }: Props) {
  const { t } = useTranslation();
  const { manifests } = usePlugins();
  const user = useAuthUser();
  const isAdmin = user.role === 'admin';
  const [configOpen, setConfigOpen] = useState(false);
  const [connectOpen, setConnectOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [isDeleting, setIsDeleting] = useState(false);
  const { data: provider } = useLiveQuery({
    query: (q) =>
      q
        .from({ providers: providerCollection })
        .where(({ providers }) => eq(providers.type, manifest.id))
        .findOne(),
  });

  const { data: connections = [] } = useLiveQuery({ query: (q) => q.from({ connections: connectionCollection }).where(({ connections }) => eq(connections.type, manifest.id)) });
  const { data: serverConfigs = [] } = useLiveQuery({ query: (q) => q.from({ configs: providerConfigCollection }).where(({ configs }) => eq(configs.type, manifest.id)) });
  const serverConfig = (serverConfigs as ProviderConfig[])[0];
  const providerInfo = getProviderInfoFromManifests(t, manifests);
  const info = providerInfo[manifest.id];
  const userConnection = connections.find((c) => c.user === user.id);
  const category = manifest.features.includes('device') ? 'device' : 'track';

  const handleAdd = async () => {
    try {
      await saveProviderConfig(manifest.id, {}, serverConfig, category);
      toast.success(t('ProviderCardActions.providerConnectedSuccess', { title: info.title }));
    } catch (error) {
      console.error(error);
      toast.error(t('ProviderCardActions.providerSaveError', { title: info.title }));
    }
  };

  const handleDelete = async () => {
    if (!provider) {
      return;
    }

    setIsDeleting(true);
    try {
      await Promise.all(connections.map((c) => connectionCollection.delete(c.id).isPersisted.promise));
      await providerCollection.delete(provider.id).isPersisted.promise;
      toast.success(t('ProviderCardActions.providerDeletedSuccess', { title: info?.title }));
      setDeleteOpen(false);
    } catch {
      toast.error(t('ProviderCardActions.providerDeleteError', { title: info?.title }));
    } finally {
      setIsDeleting(false);
    }
  };

  if (!info) {
    return null;
  }

  const Icon = info.icon;
  const isShared = manifest.scope === 'shared';
  const isConfigured = !!provider;
  const hasConnectionSchema = !!manifest.connectionSchema?.length;
  const isConnected = !hasConnectionSchema || (!!userConnection && userConnection.enabled !== false);
  const showConfigButton = isAdmin && !!manifest.configSchema?.length && !info.isAutoDiscovery;
  const showAddButton = isAdmin && !isConfigured && (!manifest.configSchema?.length || info.isAutoDiscovery);
  const showConnectButton = isConfigured && hasConnectionSchema;
  const showDeleteButton = isAdmin && isConfigured;
  const deleteOnly = showDeleteButton && !showConfigButton && !showConnectButton;
  const isUnavailable = !isConfigured && !isAdmin;
  const isAdminManaged = isConfigured && isShared && !isAdmin;
  const isDone = isConfigured && isConnected && !isAdminManaged;
  const statusIcon = isDone ? <CheckCircle2 className="h-5 w-5 text-green-500" /> : isAdminManaged ? <Lock className="h-5 w-5 text-muted-foreground" /> : <Circle className="h-5 w-5 text-muted-foreground" />;
  const showFooter = showConfigButton || showAddButton || showConnectButton || showDeleteButton;
  return (
    <Card className={`gap-4 p-5 ${isUnavailable || isAdminManaged ? 'opacity-60' : ''}`}>
      <CardHeader className="flex flex-row items-center gap-4 p-0">
        <ProviderMark provider={manifest.id} size="xl" icon={Icon} />
        <div className="min-w-0 flex-1">
          <CardTitle className="text-base leading-tight">{info.title}</CardTitle>
          {isAdminManaged && <p className="mt-0.5 text-xs text-muted-foreground">{t('Onboarding.adminManaged')}</p>}
        </div>
        <CardAction className="shrink-0">{statusIcon}</CardAction>
      </CardHeader>

      {showFooter && (
        <CardFooter className="flex gap-2 border-t p-0 pt-4">
          {showConfigButton && (
            <Button type="button" variant="outline" size="sm" className="flex-1" onClick={() => setConfigOpen(true)}>
              <Settings className="h-3.5 w-3.5 mr-1.5" />
              {t('ProviderCardActions.configure')}
            </Button>
          )}
          {showAddButton && (
            <Button type="button" variant="outline" size="sm" className="flex-1" onClick={handleAdd}>
              <Plus className="h-3.5 w-3.5 mr-1.5" />
              {t('ProviderCardActions.add')}
            </Button>
          )}
          {showConnectButton && (
            <Button type="button" variant="outline" size="sm" className="flex-1" onClick={() => setConnectOpen(true)}>
              <Link className="h-3.5 w-3.5 mr-1.5" />
              {t('ProviderCardActions.connect')}
            </Button>
          )}
          {configOpen && <ProviderConfigSheet type={manifest.id} createCategory={provider ? undefined : category} onClose={() => setConfigOpen(false)} />}
          {connectOpen && <ProviderConnectionSheet type={manifest.id} onClose={() => setConnectOpen(false)} />}
          {showDeleteButton && (
            <Dialog open={deleteOpen} onOpenChange={setDeleteOpen}>
              <DialogTrigger asChild>
                <Button variant="outline" size="sm" className={`text-destructive hover:bg-destructive/10 hover:text-destructive ${deleteOnly ? 'flex-1' : ''}`}>
                  <Trash2 className="h-3.5 w-3.5" />
                  {deleteOnly && <span className="ml-1.5">{t('ProviderCardActions.delete')}</span>}
                </Button>
              </DialogTrigger>
              <DialogContent>
                <DialogHeader>
                  <DialogTitle>{t('ProviderCardActions.deleteConfirmTitle')}</DialogTitle>
                  <DialogDescription>{t('ProviderCardActions.deleteConfirmDescription', { title: info.title })}</DialogDescription>
                </DialogHeader>
                <DialogFooter>
                  <Button variant="outline" onClick={() => setDeleteOpen(false)}>
                    {t('common.cancel')}
                  </Button>
                  <Button variant="destructive" onClick={handleDelete} disabled={isDeleting}>
                    {isDeleting ? t('ProviderCardActions.deleting') : t('ProviderCardActions.delete')}
                  </Button>
                </DialogFooter>
              </DialogContent>
            </Dialog>
          )}
        </CardFooter>
      )}
    </Card>
  );
}
