<script setup lang="ts">
import KioskCheckinScreen from '@/components/KioskCheckinScreen.vue'
import KioskSetupScreen from '@/components/KioskSetupScreen.vue'
import { useKioskStore } from '@/stores/kiosk'

const store = useKioskStore()
</script>

<template>
  <KioskCheckinScreen v-if="store.isAuthenticated && store.isEventLocked" />
  <KioskSetupScreen v-else />
</template>
