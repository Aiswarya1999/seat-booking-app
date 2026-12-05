# Node image to run the Vite dev server
FROM node:22-alpine

WORKDIR /app

# Install dependencies first (cached unless package.json changes)
COPY package*.json ./
RUN npm install

# Copy the rest of the frontend code
COPY . .

EXPOSE 5173

# "--host 0.0.0.0" makes the server reachable from outside the container.
CMD ["npm", "run", "dev", "--", "--host", "0.0.0.0"]