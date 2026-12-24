import { Component } from '@angular/core';

@Component({
    selector: 'app-canary',
    standalone: true,
    template: '<span>{{ label }}</span>',
})
export class CanaryComponent {
    readonly label = 'canary';
}
