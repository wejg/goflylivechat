// One renewal request for the console and its same-origin frames.
(function () {
    if (window !== window.top && window.parent.location.origin === location.origin && window.parent.agentActivity) {
        window.agentActivity = window.parent.agentActivity;
    } else {
        let pending, lastRenewal = 0;
        window.agentActivity = function () {
            if (pending || document.hidden || Date.now() - lastRenewal < 60000) return;
            const token = localStorage.getItem('token');
            if (!token) return;
            pending = $.ajax({
                url: '/agent/session', type: 'POST', headers: {token}, timeout: 15000,
                success(data) {
                    if (localStorage.getItem('token') !== token) return;
                    if (data.code === 400 || data.code === 401) {
                        localStorage.removeItem('token');
                        location.replace('/login');
                        return;
                    }
                    if (data.code !== 200 || !data.result?.token) return;
                    lastRenewal = Date.now();
                    localStorage.setItem('token', data.result.token);
                    window.dispatchEvent(new Event('agent-renewed'));
                },
                complete() { pending = null; }
            });
        };
        window.addEventListener('agent-logout', () => pending?.abort());
        document.addEventListener('DOMContentLoaded', window.agentActivity);
    }
    for (const type of ['pointerdown', 'keydown', 'input', 'wheel', 'touchmove']) {
        document.addEventListener(type, event => {
            if (event.isTrusted && !document.hidden) window.agentActivity();
        }, {capture:true, passive:true});
    }
})();
