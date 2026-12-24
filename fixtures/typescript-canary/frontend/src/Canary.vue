<script setup lang="ts">
import { greet } from './canary';

const label: string = greet();
</script>

<template>
    <span>{{ label }}</span>
</template>
