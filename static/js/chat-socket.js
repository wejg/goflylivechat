// One socket, one scheduled retry. Closing a page also cancels a pending reconnect.
class ChatSocket {
    constructor(url) {
        this.url = url;
        this.delay = 1000;
        this.connect();
    }

    get readyState() {
        return this.socket ? this.socket.readyState : WebSocket.CLOSED;
    }

    connect() {
        if (this.closed || this.socket) return;
        clearTimeout(this.retry);
        const socket = this.socket = new WebSocket(this.url);
        const watch = ms => {
            clearTimeout(this.deadline);
            this.deadline = setTimeout(() => {
                if (socket !== this.socket) return;
                // A blackholed connection may never finish the close handshake.
                disconnected({code:1006});
                socket.close();
            }, ms);
        };
        socket.onopen = event => {
            if (socket !== this.socket) return;
            watch(55000);
            this.delay = 1000;
            this.onopen?.(event);
        };
        socket.onmessage = event => {
            if (socket !== this.socket) return;
            watch(55000);
            this.onmessage?.(event);
        };
        const disconnected = event => {
            if (socket !== this.socket) return;
            clearTimeout(this.deadline);
            this.socket = null;
            this.retry = setTimeout(() => this.connect(), this.delay);
            this.delay = Math.min(30000, this.delay * 1.5);
            this.onconnecting?.(event);
            this.onclose?.(event);
        };
        socket.onclose = disconnected;
        watch(10000);
    }

    send(data) {
        if (this.readyState === WebSocket.OPEN) this.socket.send(data);
    }

    close() {
        this.closed = true;
        clearTimeout(this.retry);
        clearTimeout(this.deadline);
        const socket = this.socket;
        this.socket = null;
        if (socket) {
            socket.onopen = socket.onmessage = socket.onclose = null;
            socket.close();
        }
    }
}
