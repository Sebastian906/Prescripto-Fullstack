<script setup>
import { useAdminContext } from '../context/AdminContext'
import { RouterLink } from 'vue-router'
import { assets } from '../assets/assets'
import { useDoctorContext } from '../context/DoctorContext'
import { useI18n } from 'vue-i18n'

const { aToken } = useAdminContext()
const { dToken } = useDoctorContext()
const { t } = useI18n()

const adminNavItems = [
    { to: '/admin-dashboard', icon: assets.home_icon, labelKey: 'sidebar.dashboard' },
    { to: '/all-appointments', icon: assets.appointment_icon, labelKey: 'sidebar.appointments' },
    { to: '/add-doctor', icon: assets.add_icon, labelKey: 'sidebar.addDoctor' },
    { to: '/doctor-list', icon: assets.people_icon, labelKey: 'sidebar.doctorsList' },
    { to: '/specialities', icon: assets.speciality_icon, labelKey: 'sidebar.specialities' },
    { to: '/admin-reports', icon: assets.report_icon, labelKey: 'sidebar.reports' },
    { to: '/admin-ml', icon: assets.analytics_icon, labelKey: 'sidebar.mlLab' },
    { to: '/admin-notifications', icon: assets.notification_icon, labelKey: 'sidebar.notifications' },
    { to: '/admin-chat', icon: assets.chat_icon, labelKey: 'sidebar.liveChat' },
]

const doctorNavItems = [
    { to: '/doctor-dashboard', icon: assets.home_icon, labelKey: 'sidebar.dashboard' },
    { to: '/doctor-appointments', icon: assets.appointment_icon, labelKey: 'sidebar.appointments' },
    { to: '/doctor-records', icon: assets.medical_records_icon, labelKey: 'sidebar.medicalRecords' },
    { to: '/doctor-profile', icon: assets.people_icon, labelKey: 'sidebar.profile' },
    { to: '/doctor-reports', icon: assets.report_icon, labelKey: 'sidebar.reports' },
    { to: '/doctor-reviews', icon: assets.review_icon, labelKey: 'doctorReviews.title' },
]
</script>

<template>
    <div class="flex flex-col self-stretch bg-indigo-100 border-r border-neutral-400">
        <ul v-if="aToken" class="text-neutral-500 mt-5">
            <li v-for="item in adminNavItems" :key="item.to">
                <RouterLink :to="item.to" v-slot="{ isActive, href, navigate }" custom>
                    <a :href="href" @click="navigate" :class="[
                        'flex items-center gap-3 py-3.5 px-3 md:px-9 md:min-w-72 cursor-pointer transition-colors',
                        isActive
                            ? 'bg-indigo-200 border-r-4 border-indigo-500 text-indigo-600'
                            : 'hover:bg-indigo-200 text-neutral-500'
                    ]">
                        <img :src="item.icon" alt="" />
                        <p class="hidden sm:block">{{ t(item.labelKey) }}</p>
                    </a>
                </RouterLink>
            </li>
        </ul>
        <ul v-if="dToken" class="text-neutral-500 mt-5">
            <li v-for="item in doctorNavItems" :key="item.to">
                <RouterLink :to="item.to" v-slot="{ isActive, href, navigate }" custom>
                    <a :href="href" @click="navigate" :class="[
                        'flex items-center gap-3 py-3.5 px-3 md:px-9 md:min-w-72 cursor-pointer transition-colors',
                        isActive
                            ? 'bg-indigo-200 border-r-4 border-indigo-500 text-indigo-600'
                            : 'hover:bg-indigo-200 text-neutral-500'
                    ]">
                        <img :src="item.icon" alt="" />
                        <p class="hidden sm:block">{{ t(item.labelKey) }}</p>
                    </a>
                </RouterLink>
            </li>
        </ul>
    </div>
</template>