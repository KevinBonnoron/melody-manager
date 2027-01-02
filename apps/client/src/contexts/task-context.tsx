import { createContext, type ReactNode, useCallback, useContext, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { tasksClient } from '@/clients/tasks.client';
import { subscribeTasks } from '@/lib/device-presence';
import type { Task } from '@/shared';

interface TaskContextValue {
  tasks: Task[];
  activeTasks: Task[];
  hasActiveTasks: boolean;
  clearCompleted: () => void;
}

const TaskContext = createContext<TaskContextValue>({
  tasks: [],
  activeTasks: [],
  hasActiveTasks: false,
  clearCompleted: () => {},
});

export function TaskProvider({ children }: { children: ReactNode }) {
  const { t } = useTranslation();
  const [tasks, setTasks] = useState<Task[]>([]);
  const upsertTask = useCallback((task: Task) => {
    setTasks((prev) => {
      const idx = prev.findIndex((t) => t.id === task.id);
      if (idx >= 0) {
        const updated = [...prev];
        updated[idx] = task;
        return updated;
      }

      return [task, ...prev];
    });
  }, []);

  useEffect(() => subscribeTasks(upsertTask), [upsertTask]);

  const activeTasks = tasks.filter((t) => t.status === 'pending' || t.status === 'running');
  const clearCompleted = async () => {
    try {
      await tasksClient.clearCompleted();
      const completed = new Set(tasks.filter((task) => task.status !== 'pending' && task.status !== 'running'));
      setTasks((current) => current.filter((task) => !completed.has(task)));
    } catch {
      toast.error(t('AppAction.tasksError'));
    }
  };

  return <TaskContext.Provider value={{ tasks, activeTasks, hasActiveTasks: activeTasks.length > 0, clearCompleted }}>{children}</TaskContext.Provider>;
}

export function useTasks() {
  return useContext(TaskContext);
}
