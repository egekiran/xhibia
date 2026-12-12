import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import type { UserRole } from '@/types/api'

declare module 'vue-router' {
  interface RouteMeta {
    requiresAuth?: boolean
    guestOnly?: boolean
    roles?: UserRole[]
  }
}

const routes: RouteRecordRaw[] = [
  {
    path: '/',
    name: 'home',
    component: () => import('@/views/EventsHomeView.vue'),
  },
  {
    path: '/events/:slug',
    name: 'event-detail',
    component: () => import('@/views/EventDetailView.vue'),
  },
  {
    path: '/login',
    name: 'login',
    component: () => import('@/views/LoginView.vue'),
    meta: { guestOnly: true },
  },
  {
    path: '/register',
    name: 'register',
    component: () => import('@/views/RegisterView.vue'),
    meta: { guestOnly: true },
  },
  {
    path: '/checkout/:ticketTypeId',
    name: 'checkout',
    component: () => import('@/views/CheckoutView.vue'),
    meta: { requiresAuth: true },
  },
  {
    path: '/my-tickets',
    name: 'my-tickets',
    component: () => import('@/views/MyTicketsView.vue'),
    meta: { requiresAuth: true },
  },
  {
    path: '/dashboard',
    component: () => import('@/views/dashboard/DashboardLayout.vue'),
    meta: { requiresAuth: true, roles: ['super_admin', 'organizer', 'exhibitor', 'kiosk'] },
    children: [
      {
        path: '',
        name: 'dashboard-index',
        redirect: () => {
          const auth = useAuthStore()
          if (auth.canManageEvents) return '/dashboard/events'
          if (auth.canOperateDesk) return '/dashboard/desk'
          return '/dashboard/catalog'
        },
      },
      {
        path: 'events',
        name: 'dashboard-events',
        component: () => import('@/views/dashboard/DashboardEventsView.vue'),
        meta: { requiresAuth: true, roles: ['super_admin', 'organizer'] },
      },
      {
        path: 'desk',
        name: 'dashboard-desk',
        component: () => import('@/views/dashboard/DashboardDeskView.vue'),
        meta: { requiresAuth: true, roles: ['super_admin', 'organizer', 'kiosk'] },
      },
      {
        path: 'catalog',
        name: 'dashboard-catalog',
        component: () => import('@/views/dashboard/DashboardCatalogView.vue'),
        meta: { requiresAuth: true, roles: ['super_admin', 'organizer', 'exhibitor'] },
      },
      {
        path: 'reports',
        name: 'dashboard-reports',
        component: () => import('@/views/dashboard/DashboardReportsView.vue'),
        meta: { requiresAuth: true, roles: ['super_admin', 'organizer'] },
      },
    ],
  },
  {
    path: '/:pathMatch(.*)*',
    redirect: '/',
  },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
})

router.beforeEach(async (to) => {
  const auth = useAuthStore()
  if (!auth.initialized) {
    await auth.initialize()
  }

  if (to.meta.guestOnly && auth.isAuthenticated) {
    return '/'
  }

  if (to.meta.requiresAuth && !auth.isAuthenticated) {
    return {
      path: '/login',
      query: { redirect: to.fullPath },
    }
  }

  if (to.meta.roles && to.meta.roles.length > 0 && !auth.hasRole(...to.meta.roles)) {
    return '/'
  }

  return true
})

export default router
