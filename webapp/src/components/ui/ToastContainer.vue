<script setup lang="ts">
import { useToast } from '@/composables/useToast';
import Toast from './Toast.vue';

const { toasts, removeToast } = useToast();
</script>

<template>
  <div class="fixed top-4 end-4 z-50 max-w-sm w-full">
    <TransitionGroup name="toast" tag="div" class="space-y-2">
      <Toast
        v-for="toast in toasts"
        :key="toast.id"
        :toast="toast"
        @remove="removeToast"
      />
    </TransitionGroup>
  </div>
</template>

<style scoped>
.toast-enter-active,
.toast-leave-active {
  transition: all 0.3s ease;
}

.toast-enter-from {
  opacity: 0;
  transform: translateX(100%);
}

.toast-leave-to {
  opacity: 0;
  transform: translateX(100%);
}

/* Toasts sit at the inline end, so in RTL they slide in from the left */
[dir='rtl'] .toast-enter-from,
[dir='rtl'] .toast-leave-to {
  transform: translateX(-100%);
}

.toast-move {
  transition: transform 0.3s ease;
}
</style>
