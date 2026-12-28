<script setup>
import { useAdminContext } from './context/AdminContext'
import { RouterView } from 'vue-router'
import Navbar from './components/Navbar.vue'
import Login from './pages/Login.vue'
import Sidebar from './components/Sidebar.vue'
import { useDoctorContext } from './context/DoctorContext'

const { aToken } = useAdminContext()
const { dToken } = useDoctorContext()
</script>

<template>
    <div v-if="aToken || dToken" class="bg-indigo-100 min-h-screen flex flex-col">
        <Navbar />
        <div class="flex flex-1 items-stretch">
            <Sidebar />
            <div class="flex flex-1 min-w-0">
                <RouterView />
            </div>
        </div>
    </div>
    <div v-else>
        <RouterView v-if="$route.path === '/reset-password'" />
        <Login v-else />
    </div>
</template>