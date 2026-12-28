import { createRouter, createWebHistory } from 'vue-router'
import Dashboard from '../pages/Admin/Dashboard.vue'
import AllAppointments from '../pages/Admin/AllAppointments.vue'
import AddDoctor from '../pages/Admin/AddDoctor.vue'
import DoctorsList from '../pages/Admin/DoctorsList.vue'
import DoctorDashboard from '../pages/Doctor/DoctorDashboard.vue'
import DoctorAppointments from '../pages/Doctor/DoctorAppointments.vue'
import DoctorRecords from '../pages/Doctor/DoctorRecords.vue'
import DoctorProfile from '../pages/Doctor/DoctorProfile.vue'
import ResetPassword from '../pages/ResetPassword.vue'
import SpecialitiesManager from '../pages/Admin/SpecialitiesManager.vue'
import AdminReports from '../pages/Admin/AdminReports.vue'
import AdminMl from '../pages/Admin/AdminMl.vue'
import DoctorReports from '../pages/Doctor/DoctorReports.vue'
import AdminChat from '../pages/Admin/AdminChat.vue'
import AdminNotifications from '../pages/Admin/AdminNotifications.vue'
import DoctorReviews from '../pages/Doctor/DoctorReviews.vue'

const routes = [
    {
        path: '/',
        redirect: '/admin-dashboard'
    },
    // Admin routes
    {
        path: '/admin-dashboard',
        name: 'Dashboard',
        component: Dashboard
    },
    {
        path: '/all-appointments',
        name: 'AllAppointments',
        component: AllAppointments
    },
    {
        path: '/add-doctor',
        name: 'AddDoctor',
        component: AddDoctor
    },
    {
        path: '/doctor-list',
        name: 'DoctorsList',
        component: DoctorsList
    },
    {
        path: '/specialities',
        name: 'SpecialitiesManager',
        component: SpecialitiesManager,
    },
    {
        path: '/admin-reports',
        name: 'AdminReports',
        component: AdminReports,
    },
    {
        path: '/admin-ml',
        name: 'AdminMl',
        component: AdminMl,
    },
    {
        path: '/admin-chat',
        name: 'AdminChat',
        component: AdminChat,
    },
    {
        path: '/admin-notifications',
        name: 'AdminNotifications',
        component: AdminNotifications,
    },
    // Doctor routes
    {
        path: '/doctor-dashboard',
        name: 'DoctorDashboard',
        component: DoctorDashboard
    },
    {
        path: '/doctor-appointments',
        name: 'DoctorAppointments',
        component: DoctorAppointments
    },
    {
        path: '/doctor-records',
        name: 'DoctorRecords',
        component: DoctorRecords
    },
    {
        path: '/doctor-profile',
        name: 'DoctorProfile',
        component: DoctorProfile
    },
    {
        path: '/doctor-reports',
        name: 'DoctorReports',
        component: DoctorReports
    },
    {
        path: '/doctor-reviews',
        name: 'DoctorReviews',
        component: DoctorReviews,
        meta: { requiresDoctor: true },
    },
    {
        path: '/reset-password',
        name: 'ResetPassword',
        component: ResetPassword,
    },
    {
        path: '/:pathMatch(.*)*',
        redirect: '/admin-dashboard'
    }
]

const router = createRouter({
    history: createWebHistory(),
    routes
})

router.beforeEach((to) => {
    if (to.meta.requiresDoctor && !localStorage.getItem('dToken')) {
        return '/admin-dashboard'
    }
})

export default router