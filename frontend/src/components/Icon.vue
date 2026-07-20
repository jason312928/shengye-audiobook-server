<script setup lang="ts">
export type IconName = "add" | "tasks" | "voice" | "settings" | "upload" | "book" | "pause" | "play" | "stop" | "download" | "trash" | "activity" | "chevron" | "wave" | "check" | "alert" | "sun" | "moon" | "chip" | "disk" | "database" | "model" | "server";
withDefaults(defineProps<{ name: IconName; size?: number }>(), { size: 19 });
</script>

<template>
  <svg aria-hidden="true" :width="size" :height="size" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">
    <template v-if="name === 'add'"><path d="M12 5v14M5 12h14" /></template>
    <template v-else-if="name === 'tasks'"><path d="M9 6h11M9 12h11M9 18h11" /><path d="m3.5 6 1 1 2-2M3.5 12l1 1 2-2M3.5 18l1 1 2-2" /></template>
    <template v-else-if="name === 'voice'"><path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z" /><path d="M5 10v2a7 7 0 0 0 14 0v-2M12 19v3" /></template>
    <template v-else-if="name === 'settings'"><circle cx="12" cy="12" r="3" /><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1-2.8 2.8-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.6v.2h-4V21a1.7 1.7 0 0 0-1-1.6 1.7 1.7 0 0 0-1.9.3l-.1.1L4.2 17l.1-.1a1.7 1.7 0 0 0 .3-1.9A1.7 1.7 0 0 0 3 14H2.8v-4H3a1.7 1.7 0 0 0 1.6-1 1.7 1.7 0 0 0-.3-1.9L4.2 7 7 4.2l.1.1A1.7 1.7 0 0 0 9 4.6 1.7 1.7 0 0 0 10 3v-.2h4V3a1.7 1.7 0 0 0 1 1.6 1.7 1.7 0 0 0 1.9-.3l.1-.1L19.8 7l-.1.1a1.7 1.7 0 0 0-.3 1.9 1.7 1.7 0 0 0 1.6 1h.2v4H21a1.7 1.7 0 0 0-1.6 1Z" /></template>
    <template v-else-if="name === 'upload'"><path d="M12 16V4M7 9l5-5 5 5" /><path d="M4 15v4a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-4" /></template>
    <template v-else-if="name === 'book'"><path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20V4H6.5A2.5 2.5 0 0 0 4 6.5Z" /><path d="M4 6.5v13A2.5 2.5 0 0 0 6.5 22H20" /></template>
    <template v-else-if="name === 'pause'"><path d="M9 5v14M15 5v14" /></template>
    <template v-else-if="name === 'play'"><path d="m8 5 11 7-11 7Z" /></template>
    <template v-else-if="name === 'stop'"><rect x="6" y="6" width="12" height="12" rx="1" /></template>
    <template v-else-if="name === 'download'"><path d="M12 3v12m-5-5 5 5 5-5" /><path d="M5 21h14" /></template>
    <template v-else-if="name === 'trash'"><path d="M4 7h16M9 7V4h6v3M7 7l1 14h8l1-14M10 11v6M14 11v6" /></template>
    <template v-else-if="name === 'activity'"><path d="M3 12h4l2-6 4 12 2-6h6" /></template>
    <template v-else-if="name === 'chevron'"><path d="m9 18 6-6-6-6" /></template>
    <template v-else-if="name === 'wave'"><path d="M3 12h2l2-5 3 10 3-12 3 14 2-7h3" /></template>
    <template v-else-if="name === 'check'"><path d="m5 12 4 4L19 6" /></template>
    <template v-else-if="name === 'sun'"><circle cx="12" cy="12" r="4" /><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" /></template>
    <template v-else-if="name === 'moon'"><path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8Z" /></template>
    <template v-else-if="name === 'chip'"><rect x="4" y="4" width="16" height="16" rx="2" /><rect x="9" y="9" width="6" height="6" rx="1" /><path d="M9 2v2M15 2v2M9 20v2M15 20v2M20 9h2M20 15h2M2 9h2M2 15h2" /></template>
    <template v-else-if="name === 'disk'"><ellipse cx="12" cy="6" rx="8" ry="2" /><path d="M4 6v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V6" /><path d="M4 12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2" /></template>
    <template v-else-if="name === 'database'"><ellipse cx="12" cy="5" rx="9" ry="3" /><path d="M3 5v14a9 3 0 0 0 18 0V5" /><path d="M3 12a9 3 0 0 0 18 0" /></template>
    <template v-else-if="name === 'model'"><path d="M9.5 2A2.5 2.5 0 0 0 7 4.5v15a2.5 2.5 0 0 0 5 0v-15A2.5 2.5 0 0 0 9.5 2Z" /><path d="M14.5 2A2.5 2.5 0 0 0 12 4.5v15a2.5 2.5 0 0 0 5 0v-15A2.5 2.5 0 0 0 14.5 2Z" /><rect x="2" y="7" width="3" height="10" rx="1" /><rect x="19" y="7" width="3" height="10" rx="1" /></template>
    <template v-else-if="name === 'server'"><rect x="2" y="2" width="20" height="8" rx="2" /><rect x="2" y="14" width="20" height="8" rx="2" /><circle cx="6" cy="6" r="1" fill="currentColor" /><circle cx="10" cy="6" r="1" fill="currentColor" /><circle cx="6" cy="18" r="1" fill="currentColor" /><circle cx="10" cy="18" r="1" fill="currentColor" /></template>
    <template v-else><path d="M12 3 2.8 20h18.4ZM12 9v4M12 17h.01" /></template>
  </svg>
</template>
